package media

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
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

	// Header-only decode: reads dimensions in microseconds without allocating pixel buffers.
	cfg, _, err := image.DecodeConfig(f)
	if err == nil {
		w, h := cfg.Width, cfg.Height
		meta.Width = &w
		meta.Height = &h
	}

	ext := strings.ToLower(filepath.Ext(imagePath))
	if ext == ".gif" || ext == ".bmp" {
		return meta
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return meta
	}

	switch ext {
	case ".png":
		if params := extractPNGParameters(f); params != "" {
			meta.UserComment = &params
			if encoded, err := json.Marshal(map[string]string{"parameters": params}); err == nil {
				s := string(encoded)
				meta.ExifJSON = &s
			}
		}
	case ".jpg", ".jpeg":
		if tiffData := extractJPEGExifTIFF(f); len(tiffData) > 0 {
			if comment := extractTIFFUserComment(tiffData); comment != "" {
				meta.UserComment = &comment
				if encoded, err := json.Marshal(map[string]string{"UserComment": comment}); err == nil {
					s := string(encoded)
					meta.ExifJSON = &s
				}
			}
		}
	case ".webp":
		if tiffData := extractWebPExifTIFF(f); len(tiffData) > 0 {
			if comment := extractTIFFUserComment(tiffData); comment != "" {
				meta.UserComment = &comment
				if encoded, err := json.Marshal(map[string]string{"UserComment": comment}); err == nil {
					s := string(encoded)
					meta.ExifJSON = &s
				}
			}
		}
	}

	return meta
}

// extractPNGParameters scans PNG chunks for tEXt/zTXt/iTXt chunks with keyword "parameters"
// (used by AUTOMATIC1111 / Stable Diffusion), seeking past IDAT pixel chunks without reading them.
func extractPNGParameters(r io.ReadSeeker) string {
	sig := make([]byte, 8)
	if _, err := io.ReadFull(r, sig); err != nil {
		return ""
	}
	pngSig := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	if !bytes.Equal(sig, pngSig) {
		return ""
	}

	var header [8]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return ""
		}
		chunkLen := binary.BigEndian.Uint32(header[:4])
		chunkType := string(header[4:8])

		if chunkType == "IEND" {
			return ""
		}

		if (chunkType == "tEXt" || chunkType == "zTXt" || chunkType == "iTXt") && chunkLen <= 16*1024*1024 {
			data := make([]byte, chunkLen)
			if _, err := io.ReadFull(r, data); err != nil {
				return ""
			}
			// Skip 4-byte CRC
			if _, err := r.Seek(4, io.SeekCurrent); err != nil {
				return ""
			}

			if val, ok := parsePNGTextChunk(chunkType, data); ok {
				return val
			}
		} else {
			// Skip chunk payload + 4-byte CRC
			if _, err := r.Seek(int64(chunkLen)+4, io.SeekCurrent); err != nil {
				return ""
			}
		}
	}
}

func parsePNGTextChunk(chunkType string, data []byte) (string, bool) {
	nul := bytes.IndexByte(data, 0)
	if nul <= 0 {
		return "", false
	}
	keyword := string(data[:nul])
	if keyword != "parameters" {
		return "", false
	}
	rest := data[nul+1:]

	switch chunkType {
	case "tEXt":
		return strings.TrimSpace(string(rest)), true
	case "zTXt":
		if len(rest) < 2 || rest[0] != 0 {
			return "", false
		}
		inflated, err := inflateZlib(rest[1:])
		if err != nil {
			return "", false
		}
		return strings.TrimSpace(string(inflated)), true
	case "iTXt":
		// compressionFlag (1) | compressionMethod (1) | langTag\0 | translatedKeyword\0 | text
		if len(rest) < 3 {
			return "", false
		}
		compFlag := rest[0]
		rest = rest[2:]
		i1 := bytes.IndexByte(rest, 0)
		if i1 < 0 {
			return "", false
		}
		rest = rest[i1+1:]
		i2 := bytes.IndexByte(rest, 0)
		if i2 < 0 {
			return "", false
		}
		textBytes := rest[i2+1:]
		if compFlag == 1 {
			inflated, err := inflateZlib(textBytes)
			if err != nil {
				return "", false
			}
			textBytes = inflated
		}
		return strings.TrimSpace(string(textBytes)), true
	}
	return "", false
}

func inflateZlib(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(io.LimitReader(zr, 16*1024*1024))
}

// extractJPEGExifTIFF locates the APP1 Exif segment in a JPEG file and returns the raw TIFF payload.
func extractJPEGExifTIFF(r io.ReadSeeker) []byte {
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return nil
	}

	var marker [2]byte
	for {
		if _, err := io.ReadFull(r, marker[:]); err != nil {
			return nil
		}
		if marker[0] != 0xFF {
			return nil
		}
		// Skip fill 0xFF bytes
		for marker[1] == 0xFF {
			var b [1]byte
			if _, err := io.ReadFull(r, b[:]); err != nil {
				return nil
			}
			marker[1] = b[0]
		}

		// SOS (0xDA) or EOI (0xD9): stop scanning metadata
		if marker[1] == 0xDA || marker[1] == 0xD9 {
			return nil
		}
		// Standalone markers without length
		if (marker[1] >= 0xD0 && marker[1] <= 0xD7) || marker[1] == 0x01 {
			continue
		}

		var lenBuf [2]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return nil
		}
		segLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if segLen < 2 {
			return nil
		}
		payloadLen := segLen - 2

		if marker[1] == 0xE1 && payloadLen >= 6 {
			payload := make([]byte, payloadLen)
			if _, err := io.ReadFull(r, payload); err != nil {
				return nil
			}
			if bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
				return payload[6:]
			}
		} else {
			if _, err := r.Seek(int64(payloadLen), io.SeekCurrent); err != nil {
				return nil
			}
		}
	}
}

// extractWebPExifTIFF locates the RIFF "EXIF" chunk in a WebP file and returns the raw TIFF payload.
func extractWebPExifTIFF(r io.ReadSeeker) []byte {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WEBP" {
		return nil
	}

	var chunkHdr [8]byte
	for {
		if _, err := io.ReadFull(r, chunkHdr[:]); err != nil {
			return nil
		}
		fourCC := string(chunkHdr[0:4])
		chunkSize := binary.LittleEndian.Uint32(chunkHdr[4:8])
		paddedSize := int64(chunkSize)
		if chunkSize%2 == 1 {
			paddedSize++
		}

		if fourCC == "EXIF" && chunkSize <= 8*1024*1024 {
			data := make([]byte, chunkSize)
			if _, err := io.ReadFull(r, data); err != nil {
				return nil
			}
			if bytes.HasPrefix(data, []byte("Exif\x00\x00")) {
				return data[6:]
			}
			return data
		}

		if _, err := r.Seek(paddedSize, io.SeekCurrent); err != nil {
			return nil
		}
	}
}

// extractTIFFUserComment parses a raw TIFF block to extract ExifIFD tag 0x9286 (UserComment).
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

	ifd0Offset := int(order.Uint32(tiff[4:8]))
	exifOffset, ok := findIFDTagUint32(tiff, order, ifd0Offset, 0x8769)
	if !ok {
		return ""
	}

	rawBytes, ok := findIFDTagBytes(tiff, order, int(exifOffset), 0x9286)
	if !ok || len(rawBytes) == 0 {
		return ""
	}

	return CleanExifUserComment(rawBytes)
}

func findIFDTagUint32(tiff []byte, order binary.ByteOrder, offset int, targetTag uint16) (uint32, bool) {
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
			return order.Uint32(tiff[pos+8 : pos+12]), true
		}
		pos += 12
	}
	return 0, false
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
			valCount := int(order.Uint32(tiff[pos+4 : pos+8]))
			if valCount <= 0 {
				return nil, false
			}
			if valCount <= 4 {
				return tiff[pos+8 : pos+8+valCount], true
			}
			valOffset := int(order.Uint32(tiff[pos+8 : pos+12]))
			if valOffset < 0 || valOffset+valCount > len(tiff) {
				return nil, false
			}
			return tiff[valOffset : valOffset+valCount], true
		}
		pos += 12
	}
	return nil, false
}

// CleanExifUserComment strips EXIF encoding prefixes (UNICODE\x00, ASCII\x00\x00\x00)
// and decodes UTF-16 / null-interspersed Stable Diffusion comments cleanly.
func CleanExifUserComment(commentBytes []byte) string {
	if len(commentBytes) == 0 {
		return ""
	}

	if bytes.HasPrefix(commentBytes, []byte("UNICODE\x00")) {
		raw := commentBytes[8:]
		if decoded := tryDecodeUTF16(raw); decoded != "" {
			return decoded
		}
		cleaned := bytes.ReplaceAll(raw, []byte{0}, nil)
		return strings.TrimSpace(string(cleaned))
	}

	textStart := 0
	if bytes.HasPrefix(commentBytes, []byte("ASCII\x00\x00\x00")) {
		textStart = 8
	} else if len(commentBytes) > 8 {
		if idx := bytes.Index(commentBytes[8:], []byte{0, 0}); idx >= 0 {
			textStart = 8 + idx + 2
		}
	}

	raw := commentBytes[textStart:]
	cleaned := bytes.ReplaceAll(raw, []byte{0}, nil)
	return strings.TrimSpace(string(cleaned))
}

func tryDecodeUTF16(raw []byte) string {
	if len(raw) < 2 || len(raw)%2 != 0 {
		return ""
	}
	// Detect endianness: AUTOMATIC1111 writes UTF-16BE (0x00, ASCII) most commonly;
	// check first few code units for leading vs trailing zero byte.
	beZeros, leZeros := 0, 0
	sample := len(raw)
	if sample > 64 {
		sample = 64
	}
	for i := 0; i < sample; i += 2 {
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
	u16 := make([]uint16, 0, len(raw)/2)
	for i := 0; i < len(raw); i += 2 {
		v := order.Uint16(raw[i : i+2])
		if v == 0 {
			continue
		}
		u16 = append(u16, v)
	}
	return strings.TrimSpace(string(utf16.Decode(u16)))
}
