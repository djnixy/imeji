package media

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"html"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	_ "github.com/chai2010/webp"
	_ "golang.org/x/image/bmp"
)

// Metadata holds extracted media dimensions and AI/EXIF metadata.
type Metadata struct {
	Width       *int
	Height      *int
	UserComment *string
	ExifJSON    *string
}

// ExtractMetadata extracts dimensions and metadata based on media type.
func ExtractMetadata(ctx context.Context, path, ftype string) Metadata {
	switch ftype {
	case "image":
		return extractImageMetadata(path)
	case "video":
		w, h := GetVideoDimensions(ctx, path)
		return Metadata{Width: w, Height: h}
	default:
		return Metadata{}
	}
}

// GetVideoDimensions invokes ffprobe with a 5s timeout to read video stream width & height.
func GetVideoDimensions(ctx context.Context, videoPath string) (*int, *int) {
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		tctx,
		"ffprobe",
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height",
		"-of", "json",
		videoPath,
	)
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(tctx.Err(), context.DeadlineExceeded) {
			slog.Warn("ffprobe timed out", "path", videoPath)
		} else {
			slog.Debug("ffprobe failed", "path", videoPath, "err", err)
		}
		return nil, nil
	}

	var parsed struct {
		Streams []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed.Streams) == 0 {
		return nil, nil
	}
	w := parsed.Streams[0].Width
	h := parsed.Streams[0].Height
	if w == 0 && h == 0 {
		return nil, nil
	}
	return &w, &h
}

func extractImageMetadata(imagePath string) Metadata {
	var meta Metadata

	f, err := os.Open(imagePath)
	if err != nil {
		slog.Error("failed to open image for metadata", "path", imagePath, "err", err)
		return meta
	}
	defer f.Close()

	// Header-only decode for dimensions
	cfg, _, err := image.DecodeConfig(f)
	if err == nil {
		w, h := cfg.Width, cfg.Height
		meta.Width = &w
		meta.Height = &h
	}

	// Detect actual image format by magic bytes (handles mismatched file extensions like WebP saved as .png)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return meta
	}
	var magic [12]byte
	n, _ := io.ReadFull(f, magic[:])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return meta
	}

	format := detectFormatByMagic(magic[:n])
	if format == "" {
		// Fallback to extension if magic bytes didn't match
		switch strings.ToLower(filepath.Ext(imagePath)) {
		case ".png":
			format = "png"
		case ".jpg", ".jpeg":
			format = "jpeg"
		case ".webp":
			format = "webp"
		}
	}

	switch format {
	case "png":
		key, val := extractPNGMetadata(f)
		if val != "" {
			meta.UserComment = &val
			if key == "" {
				key = "parameters"
			}
			if encoded, err := json.Marshal(map[string]string{key: val}); err == nil {
				s := string(encoded)
				meta.ExifJSON = &s
			}
		}
	case "jpeg":
		if comment := extractJPEGMetadata(f); comment != "" {
			meta.UserComment = &comment
			if encoded, err := json.Marshal(map[string]string{"UserComment": comment}); err == nil {
				s := string(encoded)
				meta.ExifJSON = &s
			}
		}
	case "webp":
		if comment := extractWebPMetadata(f); comment != "" {
			meta.UserComment = &comment
			if encoded, err := json.Marshal(map[string]string{"UserComment": comment}); err == nil {
				s := string(encoded)
				meta.ExifJSON = &s
			}
		}
	}

	return meta
}

func detectFormatByMagic(b []byte) string {
	if len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "png"
	}
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xD8 {
		return "jpeg"
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return "webp"
	}
	if len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a") {
		return "gif"
	}
	return ""
}

// extractPNGMetadata scans PNG chunks for AUTOMATIC1111/Forge "parameters",
// ComfyUI "prompt"/"workflow", NovelAI "Description"/"Comment", XMP, and PNG "eXIf" chunks.
func extractPNGMetadata(r io.ReadSeeker) (string, string) {
	sig := make([]byte, 8)
	if _, err := io.ReadFull(r, sig); err != nil {
		return "", ""
	}
	pngSig := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	if !bytes.Equal(sig, pngSig) {
		return "", ""
	}

	var (
		fallbackKey string
		fallbackVal string
		exifComment string
		xmpComment  string
		header      [8]byte
	)

	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			break
		}
		chunkLen := binary.BigEndian.Uint32(header[:4])
		chunkType := string(header[4:8])

		if chunkType == "IEND" {
			break
		}

		switch {
		case (chunkType == "tEXt" || chunkType == "zTXt" || chunkType == "iTXt") && chunkLen <= 16*1024*1024:
			data := make([]byte, chunkLen)
			if _, err := io.ReadFull(r, data); err != nil {
				return fallbackKey, fallbackVal
			}
			if _, err := r.Seek(4, io.SeekCurrent); err != nil {
				return fallbackKey, fallbackVal
			}

			kw, val, ok := parsePNGTextChunkAny(chunkType, data)
			if !ok || val == "" {
				continue
			}

			kwLower := strings.ToLower(kw)
			if kwLower == "parameters" {
				return "parameters", val
			}
			if kwLower == "xml:com.adobe.xmp" {
				if xmpComment == "" {
					xmpComment = extractXMPComment([]byte(val))
				}
				continue
			}
			// Keep best fallback in priority order: usercomment > prompt > description > comment > workflow
			if fallbackVal == "" {
				switch kwLower {
				case "usercomment", "prompt", "description", "comment", "workflow", "sd-metadata", "invokeai_metadata":
					fallbackKey = "parameters"
					fallbackVal = val
				}
			} else if kwLower == "usercomment" || kwLower == "prompt" {
				fallbackKey = "parameters"
				fallbackVal = val
			}

		case chunkType == "eXIf" && chunkLen <= 8*1024*1024:
			data := make([]byte, chunkLen)
			if _, err := io.ReadFull(r, data); err != nil {
				break
			}
			if _, err := r.Seek(4, io.SeekCurrent); err != nil {
				break
			}
			if bytes.HasPrefix(data, []byte("Exif\x00\x00")) {
				data = data[6:]
			}
			if c := extractTIFFUserComment(data); c != "" {
				exifComment = c
			}

		default:
			if _, err := r.Seek(int64(chunkLen)+4, io.SeekCurrent); err != nil {
				break
			}
		}
	}

	if fallbackVal != "" {
		return fallbackKey, fallbackVal
	}
	if exifComment != "" {
		return "UserComment", exifComment
	}
	if xmpComment != "" {
		return "UserComment", xmpComment
	}
	return "", ""
}

func parsePNGTextChunkAny(chunkType string, data []byte) (string, string, bool) {
	nul := bytes.IndexByte(data, 0)
	if nul <= 0 {
		return "", "", false
	}
	keyword := string(data[:nul])
	rest := data[nul+1:]

	switch chunkType {
	case "tEXt":
		return keyword, strings.TrimSpace(string(rest)), true
	case "zTXt":
		if len(rest) < 2 || rest[0] != 0 {
			return "", "", false
		}
		inflated, err := inflateZlib(rest[1:])
		if err != nil {
			return "", "", false
		}
		return keyword, strings.TrimSpace(string(inflated)), true
	case "iTXt":
		// compressionFlag (1) | compressionMethod (1) | langTag\0 | translatedKeyword\0 | text
		if len(rest) < 3 {
			return "", "", false
		}
		compFlag := rest[0]
		rest = rest[2:]
		i1 := bytes.IndexByte(rest, 0)
		if i1 < 0 {
			return "", "", false
		}
		rest = rest[i1+1:]
		i2 := bytes.IndexByte(rest, 0)
		if i2 < 0 {
			return "", "", false
		}
		textBytes := rest[i2+1:]
		if compFlag == 1 {
			inflated, err := inflateZlib(textBytes)
			if err != nil {
				return "", "", false
			}
			textBytes = inflated
		}
		return keyword, strings.TrimSpace(string(textBytes)), true
	}
	return "", "", false
}

func inflateZlib(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(io.LimitReader(zr, 16*1024*1024))
}

// extractJPEGMetadata scans JPEG APP1 (EXIF and XMP) and COM markers until Start-Of-Scan.
func extractJPEGMetadata(r io.ReadSeeker) string {
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return ""
	}

	var (
		xmpComment string
		comComment string
		marker     [2]byte
	)

	for {
		if _, err := io.ReadFull(r, marker[:]); err != nil {
			break
		}
		if marker[0] != 0xFF {
			break
		}
		for marker[1] == 0xFF {
			var b [1]byte
			if _, err := io.ReadFull(r, b[:]); err != nil {
				return firstNonEmpty(xmpComment, comComment)
			}
			marker[1] = b[0]
		}

		// SOS (0xDA) or EOI (0xD9): stop scanning metadata
		if marker[1] == 0xDA || marker[1] == 0xD9 {
			break
		}
		// Standalone markers without length
		if (marker[1] >= 0xD0 && marker[1] <= 0xD7) || marker[1] == 0x01 {
			continue
		}

		var lenBuf [2]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			break
		}
		segLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if segLen < 2 {
			break
		}
		payloadLen := segLen - 2

		switch marker[1] {
		case 0xE1: // APP1 (EXIF or XMP)
			payload := make([]byte, payloadLen)
			if _, err := io.ReadFull(r, payload); err != nil {
				return firstNonEmpty(xmpComment, comComment)
			}
			if bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
				if c := extractTIFFUserComment(payload[6:]); c != "" {
					return c
				}
			} else if len(payload) >= 4 && (bytes.HasPrefix(payload, []byte("II*\x00")) || bytes.HasPrefix(payload, []byte("MM\x00*"))) {
				if c := extractTIFFUserComment(payload); c != "" {
					return c
				}
			} else if bytes.HasPrefix(payload, []byte("http://ns.adobe.com/xap/1.0/\x00")) && xmpComment == "" {
				xmpComment = extractXMPComment(payload[29:])
			}
		case 0xFE: // COM (JPEG comment)
			if payloadLen > 0 && payloadLen <= 1024*1024 && comComment == "" {
				payload := make([]byte, payloadLen)
				if _, err := io.ReadFull(r, payload); err != nil {
					return firstNonEmpty(xmpComment, comComment)
				}
				comComment = strings.TrimSpace(string(bytes.ReplaceAll(payload, []byte{0}, nil)))
			} else if _, err := r.Seek(int64(payloadLen), io.SeekCurrent); err != nil {
				return firstNonEmpty(xmpComment, comComment)
			}
		default:
			if _, err := r.Seek(int64(payloadLen), io.SeekCurrent); err != nil {
				return firstNonEmpty(xmpComment, comComment)
			}
		}
	}

	return firstNonEmpty(xmpComment, comComment)
}

// extractWebPMetadata scans RIFF chunks for EXIF and XMP metadata in WebP containers.
func extractWebPMetadata(r io.ReadSeeker) string {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return ""
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WEBP" {
		return ""
	}

	var (
		xmpComment string
		chunkHdr   [8]byte
	)

	for {
		if _, err := io.ReadFull(r, chunkHdr[:]); err != nil {
			break
		}
		fourCC := string(chunkHdr[0:4])
		chunkSize := binary.LittleEndian.Uint32(chunkHdr[4:8])
		pad := int64(chunkSize % 2)

		switch {
		case strings.EqualFold(fourCC, "EXIF") && chunkSize <= 8*1024*1024:
			data := make([]byte, chunkSize)
			if _, err := io.ReadFull(r, data); err != nil {
				return xmpComment
			}
			if pad > 0 {
				_, _ = r.Seek(pad, io.SeekCurrent)
			}
			if bytes.HasPrefix(data, []byte("Exif\x00\x00")) {
				data = data[6:]
			}
			if c := extractTIFFUserComment(data); c != "" {
				return c
			}
		case strings.EqualFold(fourCC, "XMP ") && chunkSize <= 8*1024*1024 && xmpComment == "":
			data := make([]byte, chunkSize)
			if _, err := io.ReadFull(r, data); err != nil {
				return xmpComment
			}
			if pad > 0 {
				_, _ = r.Seek(pad, io.SeekCurrent)
			}
			xmpComment = extractXMPComment(data)
		default:
			if _, err := r.Seek(int64(chunkSize)+pad, io.SeekCurrent); err != nil {
				break
			}
		}
	}

	return xmpComment
}

// extractTIFFUserComment parses a raw TIFF block to extract ExifIFD UserComment (0x9286),
// with fallbacks to IFD0 UserComment, XPComment (0x9C9C), ImageDescription (0x010E), and Make (0x010F).
func extractTIFFUserComment(tiff []byte) string {
	if len(tiff) < 8 {
		return ""
	}

	var order binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return ""
	}

	if order.Uint16(tiff[2:4]) != 42 {
		return ""
	}

	ifdOffset := int(order.Uint32(tiff[4:8]))
	visited := make(map[int]bool)

	var (
		xpComment string
		imgDesc   string
		makeTag   string
	)

	for ifdOffset > 0 && ifdOffset+2 <= len(tiff) && !visited[ifdOffset] {
		visited[ifdOffset] = true

		// 1. Check standard ExifIFD pointer (0x8769) -> UserComment (0x9286)
		if exifOff, ok := findIFDTagOffset(tiff, order, ifdOffset, 0x8769); ok {
			if raw, ok := findIFDTagBytes(tiff, order, exifOff, 0x9286); ok && len(raw) > 0 {
				if c := CleanExifUserComment(raw); c != "" {
					return c
				}
			}
		}

		// 2. Fallback: UserComment (0x9286) placed directly in IFD0
		if raw, ok := findIFDTagBytes(tiff, order, ifdOffset, 0x9286); ok && len(raw) > 0 {
			if c := CleanExifUserComment(raw); c != "" {
				return c
			}
		}

		// 3. Fallback: XPComment (0x9C9C, Windows UTF-16LE)
		if xpComment == "" {
			if raw, ok := findIFDTagBytes(tiff, order, ifdOffset, 0x9C9C); ok && len(raw) > 0 {
				xpComment = decodeUTF16WithOrder(raw, binary.LittleEndian)
			}
		}

		// 4. Fallback: ImageDescription (0x010E)
		if imgDesc == "" {
			if raw, ok := findIFDTagBytes(tiff, order, ifdOffset, 0x010E); ok && len(raw) > 0 {
				imgDesc = strings.TrimSpace(string(bytes.ReplaceAll(raw, []byte{0}, nil)))
			}
		}

		// 5. Fallback: Make (0x010F, used by ComfyUI animated WebP for "workflow: ...")
		if makeTag == "" {
			if raw, ok := findIFDTagBytes(tiff, order, ifdOffset, 0x010F); ok && len(raw) > 0 {
				s := strings.TrimSpace(string(bytes.ReplaceAll(raw, []byte{0}, nil)))
				if strings.HasPrefix(strings.ToLower(s), "prompt:") || strings.HasPrefix(strings.ToLower(s), "workflow:") {
					makeTag = s
				}
			}
		}

		// Advance to next IFD in chain if present
		count := int(order.Uint16(tiff[ifdOffset : ifdOffset+2]))
		nextPos := ifdOffset + 2 + count*12
		if nextPos+4 > len(tiff) {
			break
		}
		ifdOffset = int(order.Uint32(tiff[nextPos : nextPos+4]))
	}

	return firstNonEmpty(xpComment, imgDesc, makeTag)
}

func findIFDTagOffset(tiff []byte, order binary.ByteOrder, offset int, targetTag uint16) (int, bool) {
	if offset < 0 || offset+2 > len(tiff) {
		return 0, false
	}
	count := int(order.Uint16(tiff[offset : offset+2]))
	pos := offset + 2
	for i := 0; i < count; i++ {
		if pos+12 > len(tiff) {
			return 0, false
		}
		tag := order.Uint16(tiff[pos : pos+2])
		if tag == targetTag {
			typ := order.Uint16(tiff[pos+2 : pos+4])
			if typ == 3 { // SHORT
				return int(order.Uint16(tiff[pos+8 : pos+10])), true
			}
			return int(order.Uint32(tiff[pos+8 : pos+12])), true
		}
		pos += 12
	}
	return 0, false
}

func tiffTypeSize(typ uint16) int {
	switch typ {
	case 1, 2, 6, 7: // BYTE, ASCII, SBYTE, UNDEFINED
		return 1
	case 3, 8: // SHORT, SSHORT
		return 2
	case 4, 9, 11: // LONG, SLONG, FLOAT
		return 4
	case 5, 10, 12: // RATIONAL, SRATIONAL, DOUBLE
		return 8
	default:
		return 1
	}
}

func findIFDTagBytes(tiff []byte, order binary.ByteOrder, offset int, targetTag uint16) ([]byte, bool) {
	if offset < 0 || offset+2 > len(tiff) {
		return nil, false
	}
	count := int(order.Uint16(tiff[offset : offset+2]))
	pos := offset + 2
	for i := 0; i < count; i++ {
		if pos+12 > len(tiff) {
			return nil, false
		}
		tag := order.Uint16(tiff[pos : pos+2])
		if tag == targetTag {
			typ := order.Uint16(tiff[pos+2 : pos+4])
			valCount := int(order.Uint32(tiff[pos+4 : pos+8]))
			byteLen := valCount * tiffTypeSize(typ)
			if byteLen <= 0 {
				return nil, false
			}
			if byteLen <= 4 {
				return tiff[pos+8 : pos+8+byteLen], true
			}
			valOffset := int(order.Uint32(tiff[pos+8 : pos+12]))
			if valOffset < 0 || valOffset+byteLen > len(tiff) {
				return nil, false
			}
			return tiff[valOffset : valOffset+byteLen], true
		}
		pos += 12
	}
	return nil, false
}

// CleanExifUserComment strips EXIF charset prefixes (UNICODE, ASCII, JIS, Undefined)
// and decodes UTF-16BE / UTF-16LE / UTF-8 Stable Diffusion prompts cleanly.
func CleanExifUserComment(commentBytes []byte) string {
	if len(commentBytes) == 0 {
		return ""
	}

	// Standard 8-byte EXIF UserComment character code headers
	switch {
	case bytes.HasPrefix(commentBytes, []byte("UNICODE\x00")):
		raw := commentBytes[8:]
		if decoded := tryDecodeUTF16(raw); decoded != "" {
			return decoded
		}
		return cleanNullsUTF8(raw)
	case bytes.HasPrefix(commentBytes, []byte("ASCII\x00\x00\x00")):
		return cleanNullsUTF8(commentBytes[8:])
	case bytes.HasPrefix(commentBytes, []byte("JIS\x00\x00\x00\x00\x00")):
		return cleanNullsUTF8(commentBytes[8:])
	case len(commentBytes) >= 8 && bytes.Equal(commentBytes[:8], []byte{0, 0, 0, 0, 0, 0, 0, 0}):
		raw := commentBytes[8:]
		if decoded := tryDecodeUTF16(raw); decoded != "" {
			return decoded
		}
		return cleanNullsUTF8(raw)
	default:
		if decoded := tryDecodeUTF16(commentBytes); decoded != "" {
			return decoded
		}
		return cleanNullsUTF8(commentBytes)
	}
}

func cleanNullsUTF8(raw []byte) string {
	cleaned := bytes.ReplaceAll(raw, []byte{0}, nil)
	s := strings.TrimSpace(string(cleaned))
	return strings.TrimPrefix(s, "\uFEFF")
}

func tryDecodeUTF16(raw []byte) string {
	if len(raw) < 2 {
		return ""
	}

	// Check explicit UTF-16 BOM first
	if raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16WithOrder(raw[2:], binary.BigEndian)
	}
	if raw[0] == 0xFF && raw[1] == 0xFE {
		return decodeUTF16WithOrder(raw[2:], binary.LittleEndian)
	}

	// Trim stray odd trailing byte if present
	if len(raw)%2 != 0 {
		raw = raw[:len(raw)-1]
	}

	// Heuristic: look for alternating 0x00 bytes typical of UTF-16 ASCII text
	beZeros, leZeros := 0, 0
	sample := len(raw)
	if sample > 128 {
		sample = 128
	}
	for i := 0; i+1 < sample; i += 2 {
		if raw[i] == 0 && raw[i+1] != 0 {
			beZeros++
		} else if raw[i] != 0 && raw[i+1] == 0 {
			leZeros++
		}
	}
	if beZeros == 0 && leZeros == 0 {
		return ""
	}
	var order binary.ByteOrder = binary.BigEndian
	if leZeros > beZeros {
		order = binary.LittleEndian
	}
	return decodeUTF16WithOrder(raw, order)
}

func decodeUTF16WithOrder(raw []byte, order binary.ByteOrder) string {
	if len(raw) < 2 {
		return ""
	}
	if len(raw)%2 != 0 {
		raw = raw[:len(raw)-1]
	}
	u16 := make([]uint16, 0, len(raw)/2)
	for i := 0; i < len(raw); i += 2 {
		v := order.Uint16(raw[i : i+2])
		if v == 0 {
			continue
		}
		u16 = append(u16, v)
	}
	s := strings.TrimSpace(string(utf16.Decode(u16)))
	return strings.TrimPrefix(s, "\uFEFF")
}

var (
	reXMPUserComment = regexp.MustCompile(`(?is)<exif:UserComment[^>]*>.*?<rdf:li[^>]*>(.*?)</rdf:li>.*?</exif:UserComment>`)
	reXMPDescription = regexp.MustCompile(`(?is)<dc:description[^>]*>.*?<rdf:li[^>]*>(.*?)</rdf:li>.*?</dc:description>`)
)

func extractXMPComment(xmp []byte) string {
	for _, re := range []*regexp.Regexp{reXMPUserComment, reXMPDescription} {
		if m := re.FindSubmatch(xmp); len(m) == 2 {
			val := strings.TrimSpace(html.UnescapeString(string(m[1])))
			if val != "" {
				return val
			}
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
