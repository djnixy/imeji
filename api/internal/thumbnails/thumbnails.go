package thumbnails

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	_ "image/png"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chai2010/webp"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	"golang.org/x/sync/singleflight"

	"imeji/internal/media"
)

// ErrBusy is returned when on-demand thumbnail generation exceeds the fast-fail slot timeout.
var ErrBusy = errors.New("thumbnail generator busy")

// Generator manages on-demand and background thumbnail creation.
type Generator struct {
	thumbDir  string
	sem       chan struct{}
	sf        singleflight.Group
	busyBytes []byte
	vipsOnce  sync.Once
	vipsBin   string
}

// NewGenerator initializes the thumbnail directory, concurrency limiter, and in-memory busy placeholder.
func NewGenerator(thumbDir string, maxConcurrent int) (*Generator, error) {
	if err := os.MkdirAll(thumbDir, 0o755); err != nil {
		return nil, fmt.Errorf("create thumb dir: %w", err)
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 4
	}

	busyBytes, err := buildBusyPlaceholder()
	if err != nil {
		return nil, fmt.Errorf("build busy placeholder: %w", err)
	}

	return &Generator{
		thumbDir:  thumbDir,
		sem:       make(chan struct{}, maxConcurrent),
		busyBytes: busyBytes,
	}, nil
}

func (g *Generator) lookupVips() string {
	g.vipsOnce.Do(func() {
		if path, err := exec.LookPath("vipsthumbnail"); err == nil {
			g.vipsBin = path
			slog.Info("libvips thumbnail engine enabled", "bin", path)
		} else {
			slog.Warn("vipsthumbnail not found in PATH; using standard Go image resizer")
		}
	})
	return g.vipsBin
}

// BusyPlaceholder returns the pre-generated grey WebP placeholder image.
func (g *Generator) BusyPlaceholder() []byte {
	return g.busyBytes
}

// ThumbPathAndMime returns the canonical destination path and MIME type for a media item's thumbnail.
func (g *Generator) ThumbPathAndMime(mediaID int64, srcPath, mediaType string) (string, string) {
	if mediaType == "image" && strings.EqualFold(filepath.Ext(srcPath), ".gif") {
		return filepath.Join(g.thumbDir, fmt.Sprintf("%d.gif", mediaID)), "image/gif"
	}
	return filepath.Join(g.thumbDir, fmt.Sprintf("%d.webp", mediaID)), "image/webp"
}

// EnsureOnDemand generates a thumbnail with singleflight deduplication and a 1s fast-fail timeout.
func (g *Generator) EnsureOnDemand(ctx context.Context, mediaID int64, srcPath, mediaType string) (string, string, error) {
	dst, mimeType := g.ThumbPathAndMime(mediaID, srcPath, mediaType)
	if fileExists(dst) {
		return dst, mimeType, nil
	}

	key := strconv.FormatInt(mediaID, 10)
	_, err, _ := g.sf.Do(key, func() (any, error) {
		if fileExists(dst) {
			return nil, nil
		}

		// Fast-fail semaphore acquisition (1.0s timeout)
		select {
		case g.sem <- struct{}{}:
			defer func() { <-g.sem }()
		case <-time.After(1 * time.Second):
			return nil, ErrBusy
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		return nil, g.Generate(ctx, mediaID, srcPath, mediaType)
	})
	if err != nil {
		return "", "", err
	}
	return dst, mimeType, nil
}

// Generate creates the thumbnail on disk for the given media record.
func (g *Generator) Generate(ctx context.Context, mediaID int64, srcPath, mediaType string) error {
	dst, _ := g.ThumbPathAndMime(mediaID, srcPath, mediaType)
	switch mediaType {
	case "image":
		return g.createImageVersion(ctx, srcPath, dst, 600, 600, 85)
	case "audio":
		return g.createAudioThumb(dst)
	default:
		return g.createVideoThumb(ctx, srcPath, dst, 400, 400)
	}
}

// Delete removes any cached thumbnail files associated with mediaID.
func (g *Generator) Delete(mediaID int64) {
	for _, ext := range []string{".webp", ".gif", ".jpg"} {
		p := filepath.Join(g.thumbDir, fmt.Sprintf("%d%s", mediaID, ext))
		if err := os.Remove(p); err == nil {
			slog.Info("deleted thumbnail", "path", p)
		}
	}
}

func (g *Generator) createImageVersion(ctx context.Context, src, dst string, maxW, maxH int, quality float32) error {
	slog.Debug("creating image thumbnail", "src", src, "dst", dst)

	// Fast low-RAM streaming path via libvips (vipsthumbnail) for WebP outputs
	if strings.EqualFold(filepath.Ext(dst), ".webp") {
		if vipsBin := g.lookupVips(); vipsBin != "" {
			if err := g.createImageVersionVips(ctx, vipsBin, src, dst, maxW, maxH, int(quality)); err == nil {
				return nil
			} else if ctx.Err() != nil {
				return ctx.Err()
			} else {
				slog.Debug("vipsthumbnail fallback to Go decoder", "src", src, "err", err)
			}
		}
	}

	f, err := os.Open(src)
	if err != nil {
		slog.Error("failed to open image", "src", src, "err", err)
		return g.createErrorThumb(dst)
	}
	defer f.Close()

	// Fallback path (also handles animated GIF first-frame extraction and BMP)
	img, _, err := image.Decode(f)
	if err != nil {
		slog.Error("failed to decode image", "src", src, "err", err)
		return g.createErrorThumb(dst)
	}

	resized := resizeFit(img, maxW, maxH)
	if err := encodeAndSaveAtomic(dst, resized, quality); err != nil {
		slog.Error("failed to encode thumbnail", "src", src, "dst", dst, "err", err)
		return g.createErrorThumb(dst)
	}
	return nil
}

func (g *Generator) createImageVersionVips(ctx context.Context, vipsBin, src, dst string, maxW, maxH, quality int) error {
	tmpFile, err := os.CreateTemp(g.thumbDir, ".vips-*.webp")
	if err != nil {
		return err
	}
	tmpWebp := tmpFile.Name()
	_ = tmpFile.Close()
	_ = os.Remove(tmpWebp)
	defer os.Remove(tmpWebp)

	tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// '>' prevents upscaling smaller images; [Q=85] sets WebP quality
	sizeSpec := fmt.Sprintf("%dx%d>", maxW, maxH)
	outSpec := fmt.Sprintf("%s[Q=%d]", tmpWebp, quality)

	cmd := exec.CommandContext(tctx, vipsBin, src, "--size", sizeSpec, "-o", outSpec)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("vipsthumbnail: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if !fileExists(tmpWebp) {
		return errors.New("vipsthumbnail produced no output file")
	}
	return os.Rename(tmpWebp, dst)
}

func (g *Generator) createVideoThumb(ctx context.Context, src, dst string, maxW, maxH int) error {
	slog.Debug("creating video thumbnail", "src", src, "dst", dst)

	tmpFile, err := os.CreateTemp(g.thumbDir, "vid-*.jpg")
	if err != nil {
		return g.createErrorThumb(dst)
	}
	tmpJpg := tmpFile.Name()
	_ = tmpFile.Close()
	_ = os.Remove(tmpJpg)
	defer os.Remove(tmpJpg)

	// Input seeking at 1s first (fast)
	_ = runFFmpegFrame(ctx, "00:00:01.000", src, tmpJpg)

	// Fallback to 0s for very short videos
	if !fileExists(tmpJpg) {
		if err := runFFmpegFrame(ctx, "00:00:00.000", src, tmpJpg); err != nil {
			slog.Error("ffmpeg thumbnail failed", "src", src, "err", err)
			return g.createErrorThumb(dst)
		}
	}

	if !fileExists(tmpJpg) {
		slog.Warn("ffmpeg produced no frame", "src", src)
		return g.createErrorThumb(dst)
	}

	f, err := os.Open(tmpJpg)
	if err != nil {
		return g.createErrorThumb(dst)
	}
	defer f.Close()

	img, err := jpeg.Decode(f)
	if err != nil {
		slog.Error("failed to decode ffmpeg frame", "src", src, "err", err)
		return g.createErrorThumb(dst)
	}

	resized := resizeFit(img, maxW, maxH)
	if err := encodeAndSaveAtomic(dst, resized, 85); err != nil {
		return g.createErrorThumb(dst)
	}
	return nil
}

func runFFmpegFrame(ctx context.Context, seek, src, dst string) error {
	tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		tctx,
		"ffmpeg",
		"-y",
		"-ss", seek,
		"-i", src,
		"-vframes", "1",
		"-strict", "unofficial",
		dst,
	)
	return cmd.Run()
}

func (g *Generator) createAudioThumb(dst string) error {
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	bg := color.RGBA{R: 50, G: 50, B: 50, A: 255}
	fg := color.RGBA{R: 100, G: 100, B: 100, A: 255}
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	const cx, cy, r = 300, 300, 150
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= r*r {
				img.SetRGBA(x, y, fg)
			}
		}
	}
	return encodeAndSaveAtomic(dst, img, 85)
}

func (g *Generator) createErrorThumb(dst string) error {
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	bg := color.RGBA{R: 50, G: 0, B: 0, A: 255}
	fg := color.RGBA{R: 200, G: 50, B: 50, A: 255}
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	const halfWidth = 10
	for t := 150; t <= 450; t++ {
		for dy := -halfWidth; dy <= halfWidth; dy++ {
			for dx := -halfWidth; dx <= halfWidth; dx++ {
				img.SetRGBA(t+dx, t+dy, fg)
				img.SetRGBA((600-t)+dx, t+dy, fg)
			}
		}
	}
	return encodeAndSaveAtomic(dst, img, 85)
}

func buildBusyPlaceholder() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	bg := color.RGBA{R: 100, G: 100, B: 100, A: 255}
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, &webp.Options{Lossless: false, Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// resizeFit scales src down proportionally so it fits within maxW x maxH (never upscales).
func resizeFit(src image.Image, maxW, maxH int) image.Image {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 || (srcW <= maxW && srcH <= maxH) {
		return src
	}

	scaleW := float64(maxW) / float64(srcW)
	scaleH := float64(maxH) / float64(srcH)
	scale := math.Min(scaleW, scaleH)

	dstW := int(math.Max(1, math.Round(float64(srcW)*scale)))
	dstH := int(math.Max(1, math.Round(float64(srcH)*scale)))

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

func encodeAndSaveAtomic(dst string, img image.Image, quality float32) error {
	var buf bytes.Buffer
	ext := strings.ToLower(filepath.Ext(dst))
	switch ext {
	case ".gif":
		if err := gif.Encode(&buf, img, nil); err != nil {
			return err
		}
	case ".jpg", ".jpeg":
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: int(quality)}); err != nil {
			return err
		}
	default:
		if err := webp.Encode(&buf, img, &webp.Options{Lossless: false, Quality: quality}); err != nil {
			return err
		}
	}
	return media.WriteFileAtomic(dst, buf.Bytes(), 0o644)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
