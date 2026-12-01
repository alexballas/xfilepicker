package dialog

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif" // register decoders for the supported image formats
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// thumbnailSize is the longest side of a generated thumbnail, in pixels:
	// enough for a 64pt grid icon at zoom 2.0 on a 2x display.
	thumbnailSize = 256

	// Sources beyond these limits are not decoded: they would take seconds
	// and hundreds of megabytes for a 64pt preview. The file icon stays.
	maxThumbnailSourceBytes  = 80 << 20
	maxThumbnailSourcePixels = 60_000_000

	// largeSourcePixels marks images big enough (about 300MB transient
	// memory at 60MP) that only one is decoded at a time; see largeDecodes.
	largeSourcePixels = 16_000_000

	// defaultFFmpegTimeout bounds one ffmpeg run, so a file that makes ffmpeg
	// hang cannot occupy a worker.
	defaultFFmpegTimeout = 8 * time.Second
)

// largeDecodes admits one large image decode at a time, so a folder of
// camera RAW-sized JPEGs cannot make every worker hold one in memory at once.
var largeDecodes = make(chan struct{}, 1)

var (
	errSourceTooLarge = errors.New("image too large for a thumbnail")
	errNoFFmpeg       = errors.New("ffmpeg not available")
	errEmptyFrame     = errors.New("ffmpeg produced no frame")
)

// renderThumbnail makes the thumbnail for path from the image itself, a
// video frame or audio artwork. sidecars are the pre-scanned artwork
// candidates of an audio file's folder.
func (m *ThumbnailManager) renderThumbnail(path string, size int64, sidecars []audioArtworkCandidate) (*image.RGBA, error) {
	var src image.Image
	var err error
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case m.decode != nil:
		src, err = m.decode(path)
	case isSupportedImage(ext):
		return imageThumbnail(path, size)
	case isSupportedVideo(ext):
		src, err = m.videoFrame(path)
		if err != nil && isSupportedAudio(ext) {
			// .mp4 may be an audio file with cover art (or ffmpeg is missing).
			src, err = loadAudioArtworkFrom(path, sidecars)
		}
	case isSupportedAudio(ext):
		src, err = loadAudioArtworkFrom(path, sidecars)
	default:
		err = errors.New("unsupported thumbnail source")
	}
	if err != nil {
		return nil, err
	}
	if src == nil || src.Bounds().Empty() {
		return nil, errors.New("empty thumbnail source")
	}
	return makeThumbnail(src, 1), nil
}

// imageThumbnail decodes an image file, after checking that it is small
// enough to be worth it, and makes its thumbnail turned upright by its EXIF
// orientation.
func imageThumbnail(path string, size int64) (*image.RGBA, error) {
	if size > maxThumbnailSourceBytes {
		return nil, errSourceTooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	cfg, format, err := image.DecodeConfig(bufio.NewReader(f))
	if err != nil {
		return nil, err
	}
	pixels := int64(cfg.Width) * int64(cfg.Height)
	if cfg.Width <= 0 || cfg.Height <= 0 || pixels > maxThumbnailSourcePixels {
		return nil, errSourceTooLarge
	}
	if pixels > largeSourcePixels {
		// Held until the full-size image has been scaled and can be freed.
		largeDecodes <- struct{}{}
		defer func() { <-largeDecodes }()
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bufio.NewReader(f))
	if err != nil {
		return nil, err
	}
	if img.Bounds().Empty() {
		return nil, errors.New("empty image")
	}
	orientation := 1
	if format == "jpeg" {
		orientation = jpegOrientation(io.NewSectionReader(f, 0, maxEXIFScan))
	}
	return makeThumbnail(img, orientation), nil
}

func loadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	img, _, err := image.Decode(bufio.NewReader(f))
	return img, err
}

// makeThumbnail scales src so its longest side is at most thumbnailSize,
// keeping its exact aspect ratio and alpha (there is no background or
// letterbox), then turns it upright.
func makeThumbnail(src image.Image, orientation int) *image.RGBA {
	b := src.Bounds()
	w, h := fitWithin(b.Dx(), b.Dy(), thumbnailSize)
	return applyOrientation(downscale(src, w, h), orientation)
}

// fitWithin returns the size of a w x h image scaled to fit in a limit x
// limit square, never enlarging it.
func fitWithin(w, h, limit int) (int, int) {
	if w <= limit && h <= limit {
		return w, h
	}
	if w >= h {
		return limit, max(1, (h*limit+w/2)/w)
	}
	return max(1, (w*limit+h/2)/h), limit
}

// downscale resizes src to exactly w x h. Large reductions first halve the
// image repeatedly (an exact 2:1 bilinear step averages 2x2 blocks, so this
// is a cheap box filter), then finish with Catmull-Rom from at most 4x the
// target. That is sharp and free of aliasing at a fraction of the cost of
// running Catmull-Rom over a multi-megapixel source.
func downscale(src image.Image, w, h int) *image.RGBA {
	cur := src
	for {
		b := cur.Bounds()
		if b.Dx()/2 < 2*w || b.Dy()/2 < 2*h {
			break
		}
		half := image.NewRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()/2))
		draw.ApproxBiLinear.Scale(half, half.Bounds(), cur, b, draw.Src, nil)
		cur = half
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	b := cur.Bounds()
	if b.Dx() == w && b.Dy() == h {
		draw.Draw(dst, dst.Bounds(), cur, b.Min, draw.Src)
		return dst
	}
	draw.CatmullRom.Scale(dst, dst.Bounds(), cur, b, draw.Src, nil)
	return dst
}

// ffmpegBinary returns the ffmpeg executable to use: the configured path, or
// the one found on PATH (looked up once). "" means video thumbnails are off.
func (m *ThumbnailManager) ffmpegBinary() string {
	if p := m.ffmpegPath.Load(); p != nil && *p != "" {
		return *p
	}
	m.lookOnce.Do(func() {
		m.lookPath, _ = exec.LookPath("ffmpeg")
	})
	return m.lookPath
}

// videoFrame grabs one frame three seconds in (where intros and black fades
// are usually over), falling back to the first frame for shorter clips.
func (m *ThumbnailManager) videoFrame(path string) (image.Image, error) {
	bin := m.ffmpegBinary()
	if bin == "" {
		return nil, errNoFFmpeg
	}
	img, err := m.runFFmpeg(bin, path, 3)
	if errors.Is(err, errEmptyFrame) {
		img, err = m.runFFmpeg(bin, path, 0)
	}
	return img, err
}

// runFFmpeg extracts a single frame at seek seconds as a PNG on stdout, scaled
// down by ffmpeg to at most thumbnailSize so little data crosses the pipe.
// The run is killed after the timeout.
func (m *ThumbnailManager) runFFmpeg(bin, path string, seek int) (image.Image, error) {
	timeout := m.ffmpegTimeout
	if timeout <= 0 {
		timeout = defaultFFmpegTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	limit := strconv.Itoa(thumbnailSize)
	cmd := exec.CommandContext(ctx, bin,
		"-nostdin", "-hide_banner", "-loglevel", "error",
		"-ss", strconv.Itoa(seek),
		// The file: protocol keeps names containing ':' (or starting with
		// '-') from being read as another protocol or an option.
		"-i", "file:"+path,
		"-an", "-sn", "-dn",
		"-frames:v", "1",
		"-vf", "scale='min("+limit+",iw)':'min("+limit+",ih)':force_original_aspect_ratio=decrease",
		"-f", "image2pipe", "-c:v", "png", "-")
	applyHiddenWindow(cmd)
	// If a killed ffmpeg left a child holding the pipe, stop waiting for it.
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	// Seeking past the end of a short clip succeeds without a frame.
	if out.Len() == 0 {
		return nil, errEmptyFrame
	}
	img, _, err := image.Decode(&out)
	return img, err
}

func isSupportedImage(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

func isSupportedVideo(ext string) bool {
	return ext == ".mp4" || ext == ".mkv" || ext == ".avi" || ext == ".webm" || ext == ".mov"
}

func isSupportedAudio(ext string) bool {
	switch ext {
	case ".mp3", ".m4a", ".mp4", ".flac", ".ogg", ".oga", ".opus", ".wav":
		return true
	default:
		return false
	}
}
