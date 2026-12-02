package dialog

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/storage"
)

func TestThumbnailManager_Video_AspectRatio(t *testing.T) {
	// 1. Check for ffmpeg
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found")
	}

	// 2. Create a dummy video file with specific aspect ratio (e.g., 320x180 - 16:9)
	tmpDir := t.TempDir()
	videoPath := filepath.Join(tmpDir, "test_video_16_9.mp4")

	// Create a 1-second video with red color. It is shorter than the 3s seek
	// point, so this also covers the retry from the first frame.
	cmd := exec.Command("ffmpeg", "-f", "lavfi", "-i", "color=c=red:s=320x180:d=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-y", videoPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("failed to create video: %v, output: %s", err, out)
	}

	SetFFmpegPath("ffmpeg")
	manager := GetThumbnailManager()

	result := make(chan *canvas.Image, 1)
	manager.Load(storage.NewFileURI(videoPath), func(img *canvas.Image) {
		result <- img
	})

	var thumb *canvas.Image
	select {
	case thumb = <-result:
	case <-time.After(10 * time.Second):
		t.Fatal("Timeout waiting for thumbnail")
	}
	if thumb == nil || thumb.Image == nil {
		t.Fatal("Thumbnail generation failed")
	}

	// The thumbnail keeps the video's exact 16:9 shape: no letterbox bars.
	bounds := thumb.Image.Bounds()
	if bounds.Dx() != 256 || bounds.Dy() != 144 {
		t.Fatalf("Expected 256x144 thumbnail, got %dx%d", bounds.Dx(), bounds.Dy())
	}
	for _, p := range []image.Point{{128, 1}, {128, 72}, {128, 142}, {1, 72}, {254, 72}} {
		r, g, b, _ := thumb.Image.At(p.X, p.Y).RGBA()
		if r < 50000 || g > 10000 || b > 10000 {
			t.Errorf("pixel %v = R:%d G:%d B:%d, want red video content", p, r, g, b)
		}
	}
}

// testImageFile writes a w x h image filled with c in the given format.
func testImageFile(t *testing.T, path string, w, h int, c color.Color) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	var err error
	if strings.HasSuffix(path, ".png") {
		err = png.Encode(&buf, img)
	} else {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95})
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waitThumbnail requests path and waits for the result.
func waitThumbnail(t *testing.T, m *ThumbnailManager, path string) image.Image {
	t.Helper()
	got := make(chan image.Image, 1)
	m.Request(storage.NewFileURI(path), func(img image.Image, _ bool) { got <- img })
	select {
	case img := <-got:
		return img
	case <-time.After(5 * time.Second):
		t.Fatalf("timeout waiting for the thumbnail of %s", path)
		return nil
	}
}

// waitFile waits for a disk cache entry, which is written just after the
// thumbnail is delivered.
func waitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("disk cache entry missing: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitIdle waits until m has no queued or running jobs.
func waitIdle(t *testing.T, m *ThumbnailManager) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for m.pendingCount() > 0 {
		if time.Now().After(deadline) {
			t.Fatal("thumbnail jobs did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestThumbnail_LandscapeKeepsAspectWithoutBars(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "landscape.jpg")
	testImageFile(t, path, 640, 420, color.NRGBA{R: 240, G: 240, B: 240, A: 255})

	m := &ThumbnailManager{cacheDir: filepath.Join(dir, "cache")}
	img := waitThumbnail(t, m, path)
	if got := img.Bounds().Size(); got != image.Pt(256, 168) {
		t.Fatalf("size = %v, want 256x168", got)
	}
	// No black rows: the first and last rows are image content.
	for _, y := range []int{0, 167} {
		r, g, b, _ := img.At(128, y).RGBA()
		if r < 50000 || g < 50000 || b < 50000 {
			t.Fatalf("row %d is dark (%d,%d,%d): letterboxed", y, r, g, b)
		}
	}

	// An opaque thumbnail is stored as JPEG.
	key, err := m.generateCacheKey(path)
	if err != nil {
		t.Fatal(err)
	}
	waitFile(t, filepath.Join(m.cacheDir, key+".jpg"))
}

func TestThumbnail_PortraitAndSmallImages(t *testing.T) {
	dir := t.TempDir()
	portrait := filepath.Join(dir, "portrait.png")
	testImageFile(t, portrait, 300, 1000, color.NRGBA{G: 200, A: 255})
	small := filepath.Join(dir, "small.png")
	testImageFile(t, small, 40, 30, color.NRGBA{B: 200, A: 255})

	m := &ThumbnailManager{}
	if got := waitThumbnail(t, m, portrait).Bounds().Size(); got != image.Pt(77, 256) {
		t.Fatalf("portrait size = %v, want 77x256", got)
	}
	// Small images are never enlarged.
	if got := waitThumbnail(t, m, small).Bounds().Size(); got != image.Pt(40, 30) {
		t.Fatalf("small size = %v, want 40x30", got)
	}
}

func TestThumbnail_TransparentPNGKeepsAlpha(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "icon.png")
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for y := range 100 {
		for x := range 100 {
			if x >= 25 && x < 75 && y >= 25 && y < 75 {
				img.Set(x, y, color.NRGBA{R: 255, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	m := &ThumbnailManager{cacheDir: filepath.Join(dir, "cache")}
	thumb := waitThumbnail(t, m, path)
	if _, _, _, a := thumb.At(2, 2).RGBA(); a != 0 {
		t.Fatalf("corner alpha = %d, want transparent", a)
	}
	if _, _, _, a := thumb.At(50, 50).RGBA(); a != 0xffff {
		t.Fatalf("centre alpha = %d, want opaque", a)
	}

	// It is cached as PNG, and the disk copy keeps the alpha too.
	key, err := m.generateCacheKey(path)
	if err != nil {
		t.Fatal(err)
	}
	waitFile(t, filepath.Join(m.cacheDir, key+".png"))
	disk := m.loadDiskCache(key)
	if disk == nil {
		t.Fatal("disk cache miss")
	}
	if _, _, _, a := disk.At(2, 2).RGBA(); a != 0 {
		t.Fatalf("disk copy corner alpha = %d, want transparent", a)
	}
	leftovers, _ := filepath.Glob(filepath.Join(m.cacheDir, "*.tmp"))
	if len(leftovers) != 0 {
		t.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestThumbnail_TooManyPixelsIsSkipped(t *testing.T) {
	// A PNG header claiming 10000x10000 pixels: DecodeConfig sees the size
	// and the decode (and its allocation) never happens.
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	// IHDR width and height sit at offsets 16 and 20, followed by its CRC
	// (over the chunk type and data) at offset 29.
	for i, v := range []byte{0, 0, 0x27, 0x10, 0, 0, 0x27, 0x10} {
		data[16+i] = v
	}
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	path := filepath.Join(t.TempDir(), "huge.png")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := imageThumbnail(path, int64(len(data))); !errors.Is(err, errSourceTooLarge) {
		t.Fatalf("err = %v, want errSourceTooLarge", err)
	}
	if _, err := imageThumbnail(path, maxThumbnailSourceBytes+1); !errors.Is(err, errSourceTooLarge) {
		t.Fatalf("err = %v, want errSourceTooLarge for an oversized file", err)
	}
}

func TestFitWithin(t *testing.T) {
	for _, tc := range []struct{ w, h, ww, wh int }{
		{640, 420, 256, 168},
		{420, 640, 168, 256},
		{256, 256, 256, 256},
		{100, 50, 100, 50},
		{5000, 1, 256, 1},
		{1920, 1080, 256, 144},
	} {
		if w, h := fitWithin(tc.w, tc.h, 256); w != tc.ww || h != tc.wh {
			t.Errorf("fitWithin(%d, %d) = %dx%d, want %dx%d", tc.w, tc.h, w, h, tc.ww, tc.wh)
		}
	}
}

func TestDownscale_LargeSourceAveragesFineDetail(t *testing.T) {
	// One-pixel black and white stripes average to mid grey; point sampling
	// would produce solid black or white columns instead.
	src := image.NewRGBA(image.Rect(0, 0, 2048, 1024))
	for i := 0; i < len(src.Pix); i += 4 {
		v := uint8(0)
		if (i/4)%2 == 0 {
			v = 255
		}
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = v, v, v, 255
	}
	dst := downscale(src, 256, 128)
	if got := dst.Bounds().Size(); got != image.Pt(256, 128) {
		t.Fatalf("size = %v", got)
	}
	for _, x := range []int{10, 11, 100, 201} {
		r, _, _, _ := dst.At(x, 64).RGBA()
		if r < 0x6000 || r > 0xa000 {
			t.Fatalf("pixel %d = %#x, want mid grey", x, r)
		}
	}
}

func TestThumbLRU_EvictsOldestAndPromotesHits(t *testing.T) {
	var c thumbLRU
	img := image.NewRGBA(image.Rect(0, 0, 10, 10)) // 400 bytes
	c.budget = 3 * thumbCost(img)

	stamp := func(name string) thumbStamp { return thumbStamp{path: name, size: 1, mod: 1} }
	c.put(stamp("a"), img)
	c.put(stamp("b"), img)
	c.put(stamp("c"), img)
	if c.get(stamp("a")) == nil { // promote a
		t.Fatal("a missing")
	}
	c.put(stamp("d"), img) // evicts b, the least recently used

	if c.get(stamp("b")) != nil {
		t.Fatal("b should have been evicted")
	}
	for _, name := range []string{"a", "c", "d"} {
		if c.get(stamp(name)) == nil {
			t.Fatalf("%s should still be cached", name)
		}
	}
	if bytes, n := c.usage(); bytes > c.budget || n != 3 {
		t.Fatalf("usage = %d bytes, %d entries; budget %d", bytes, n, c.budget)
	}

	// Thousands of insertions never exceed the budget.
	for i := range 5000 {
		c.put(thumbStamp{path: "f", size: int64(i), mod: 1}, img)
		c.put(thumbStamp{path: string(rune('g' + i%50)), size: 1, mod: int64(i)}, img)
		if bytes, _ := c.usage(); bytes > c.budget {
			t.Fatalf("usage %d exceeds budget %d", bytes, c.budget)
		}
	}

	// An image larger than the whole budget is not cached at all.
	c.put(stamp("huge"), image.NewRGBA(image.Rect(0, 0, 100, 100)))
	if c.get(stamp("huge")) != nil {
		t.Fatal("oversized image cached")
	}
}

func TestThumbLRU_NewVersionReplacesOld(t *testing.T) {
	var c thumbLRU
	old := image.NewRGBA(image.Rect(0, 0, 1, 1))
	cur := image.NewRGBA(image.Rect(0, 0, 2, 2))
	v1 := thumbStamp{path: "/p.jpg", size: 10, mod: 1}
	v2 := thumbStamp{path: "/p.jpg", size: 12, mod: 2}
	c.put(v1, old)
	c.put(v2, cur)

	if c.get(v1) != nil {
		t.Fatal("stale version still cached")
	}
	if c.newest("/p.jpg") != cur || c.lookup("/p.jpg", v2) != cur {
		t.Fatal("newest version not returned")
	}
	// A caller that knows the file changed again misses.
	if c.lookup("/p.jpg", thumbStamp{path: "/p.jpg", size: 13, mod: 3}) != nil {
		t.Fatal("lookup ignored the wanted version")
	}
	if _, n := c.usage(); n != 1 {
		t.Fatalf("entries = %d, want 1", n)
	}
}

// gatedDecoder is a decode hook that counts calls per path and blocks until
// released, so tests control what the workers are doing.
type gatedDecoder struct {
	mu      sync.Mutex
	calls   map[string]int
	started chan string
	release chan struct{}
}

func newGatedDecoder() *gatedDecoder {
	return &gatedDecoder{calls: map[string]int{}, started: make(chan string, 100), release: make(chan struct{})}
}

func (d *gatedDecoder) decode(path string) (image.Image, error) {
	path = filepath.FromSlash(path) // URI paths read "C:/..." on Windows
	d.mu.Lock()
	d.calls[path]++
	d.mu.Unlock()
	d.started <- path
	<-d.release
	return image.NewRGBA(image.Rect(0, 0, 8, 8)), nil
}

func (d *gatedDecoder) count(path string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls[path]
}

func touchFiles(t *testing.T, dir string, names ...string) []string {
	t.Helper()
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(dir, name)
		if err := os.WriteFile(paths[i], []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

func TestThumbnailRequest_DedupesConcurrentRequests(t *testing.T) {
	d := newGatedDecoder()
	m := &ThumbnailManager{workerCount: 2, decode: d.decode}
	paths := touchFiles(t, t.TempDir(), "a.png")
	uri := storage.NewFileURI(paths[0])

	var delivered atomic.Int32
	done := make(chan struct{}, 2)
	cb := func(img image.Image, fromMemory bool) {
		if img == nil || fromMemory {
			t.Errorf("unexpected delivery: %v, fromMemory=%v", img, fromMemory)
		}
		delivered.Add(1)
		done <- struct{}{}
	}
	m.Request(uri, cb)
	<-d.started // the first request is being decoded
	m.Request(uri, cb)
	close(d.release)
	for range 2 {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("callbacks not called")
		}
	}
	if n := d.count(paths[0]); n != 1 {
		t.Fatalf("decoded %d times, want 1", n)
	}

	// Now it is in memory: the callback runs synchronously.
	var sync bool
	m.Request(uri, func(_ image.Image, fromMemory bool) { sync = fromMemory })
	if !sync {
		t.Fatal("memory hit was not delivered synchronously")
	}
}

func TestThumbnailRequest_RequestAfterAbandonStartsFreshJob(t *testing.T) {
	// Drive the queue by hand (no workers) to hit the window between a
	// worker finding its job unwanted and retiring it.
	m := &ThumbnailManager{}
	m.startOnce.Do(func() {
		m.reqCond = sync.NewCond(&m.reqLock)
		m.pending = make(map[string]*thumbJob)
	})
	uri := storage.NewFileURI(filepath.Join(t.TempDir(), "back.png"))

	cancel := m.Request(uri, func(image.Image, bool) {})
	job := m.next() // a worker picks it up
	cancel()        // the cell scrolls away
	if m.wanted(job) {
		t.Fatal("job with no requesters reported as wanted")
	}
	// The cell scrolls back before the worker has retired the job.
	m.Request(uri, func(image.Image, bool) {})
	m.finish(job, nil)
	if n := m.pendingCount(); n != 1 {
		t.Fatalf("pending = %d, want the new request queued as its own job", n)
	}
	if fresh := m.next(); fresh == job || len(fresh.subs) != 1 {
		t.Fatal("new request joined the abandoned job")
	}
}

func TestThumbnailRequest_CancelledJobIsSkipped(t *testing.T) {
	d := newGatedDecoder()
	m := &ThumbnailManager{workerCount: 1, decode: d.decode}
	paths := touchFiles(t, t.TempDir(), "busy.png", "gone.png")

	m.Request(storage.NewFileURI(paths[0]), func(image.Image, bool) {})
	<-d.started // the only worker is now busy

	called := false
	cancel1 := m.Request(storage.NewFileURI(paths[1]), func(image.Image, bool) { called = true })
	cancel2 := m.Request(storage.NewFileURI(paths[1]), func(image.Image, bool) { called = true })
	cancel1()
	if m.pendingCount() != 2 {
		t.Fatal("job dropped while a requester still wants it")
	}
	cancel2()
	cancel2() // cancelling twice is harmless
	if n := m.pendingCount(); n != 1 {
		t.Fatalf("pending = %d, want only the running job", n)
	}

	close(d.release)
	waitIdle(t, m)
	if d.count(paths[1]) != 0 || called {
		t.Fatal("cancelled job was decoded or delivered")
	}
}

func TestThumbnailRequest_FastScrollKeepsQueueBounded(t *testing.T) {
	d := newGatedDecoder()
	m := &ThumbnailManager{workerCount: 1, decode: d.decode}
	dir := t.TempDir()
	block := touchFiles(t, dir, "block.png")
	m.Request(storage.NewFileURI(block[0]), func(image.Image, bool) {})
	<-d.started

	// Scroll through 10k images, 30 visible cells at a time: each cell
	// cancels its request when it is recycled for the next file.
	const visible = 30
	var cells [visible]func()
	for i := range 10_000 {
		cell := i % visible
		if cells[cell] != nil {
			cells[cell]()
		}
		path := filepath.Join(dir, "img"+strconv.Itoa(i)+".jpg")
		cells[cell] = m.Request(storage.NewFileURI(path), func(image.Image, bool) {})
		if n := m.pendingCount(); n > visible+1 {
			t.Fatalf("pending = %d after %d requests, want <= %d", n, i+1, visible+1)
		}
	}
	for _, cancel := range cells {
		cancel()
	}
	if n := m.pendingCount(); n != 1 {
		t.Fatalf("pending after cancelling every cell = %d, want only the running job", n)
	}
	close(d.release)
	waitIdle(t, m)
}

func TestThumbnailRequest_NewestFirst(t *testing.T) {
	d := newGatedDecoder()
	m := &ThumbnailManager{workerCount: 1, decode: d.decode}
	paths := touchFiles(t, t.TempDir(), "block.png", "old.png", "new.png")

	m.Request(storage.NewFileURI(paths[0]), func(image.Image, bool) {})
	<-d.started
	m.Request(storage.NewFileURI(paths[1]), func(image.Image, bool) {})
	m.Request(storage.NewFileURI(paths[2]), func(image.Image, bool) {})

	d.release <- struct{}{} // finish block
	if got := <-d.started; got != paths[2] {
		t.Fatalf("worker took %s, want the newest request", filepath.Base(got))
	}
	close(d.release)
	waitIdle(t, m)
}

func TestThumbnailRequest_FailuresAreNotRetriedForAWhile(t *testing.T) {
	var calls atomic.Int32
	now := time.Unix(1_000_000, 0)
	var clock sync.Mutex
	m := &ThumbnailManager{
		workerCount: 1,
		decode: func(string) (image.Image, error) {
			calls.Add(1)
			return nil, errors.New("broken")
		},
		now: func() time.Time {
			clock.Lock()
			defer clock.Unlock()
			return now
		},
	}
	paths := touchFiles(t, t.TempDir(), "broken.mp4")
	uri := storage.NewFileURI(paths[0])
	request := func() {
		m.Request(uri, func(image.Image, bool) { t.Error("failed thumbnail delivered") })
		waitIdle(t, m)
	}

	request()
	request()
	if n := calls.Load(); n != 1 {
		t.Fatalf("decode calls = %d within the TTL, want 1", n)
	}

	clock.Lock()
	now = now.Add(thumbnailFailureTTL + time.Second)
	clock.Unlock()
	request()
	if n := calls.Load(); n != 2 {
		t.Fatalf("decode calls = %d after the TTL, want 2", n)
	}

	// A changed file is a new version and is tried again at once.
	if err := os.WriteFile(paths[0], []byte("fixed video"), 0o644); err != nil {
		t.Fatal(err)
	}
	request()
	if n := calls.Load(); n != 3 {
		t.Fatalf("decode calls = %d after the file changed, want 3", n)
	}
}

func TestThumbnailManager_HungFFmpegIsKilled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a fake ffmpeg")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &ThumbnailManager{ffmpegTimeout: 200 * time.Millisecond}
	m.ffmpegPath.Store(&fake)

	start := time.Now()
	if _, err := m.videoFrame(filepath.Join(dir, "clip.mkv")); err == nil {
		t.Fatal("expected a timeout error")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("hung ffmpeg ran for %v", took)
	}
}

func TestThumbnailManager_NoFFmpegSkipsVideo(t *testing.T) {
	m := &ThumbnailManager{}
	empty := ""
	m.ffmpegPath.Store(&empty)
	m.lookOnce.Do(func() {}) // as if ffmpeg was not found on PATH
	if _, err := m.videoFrame("clip.mkv"); !errors.Is(err, errNoFFmpeg) {
		t.Fatalf("err = %v, want errNoFFmpeg", err)
	}
}

func TestThumbnailRect_FitsImageShape(t *testing.T) {
	cell := calculateItemSizeWithZoom(GridView, 1)
	boxPos, box := iconRect(cell, GridView, 1)

	pos, size := thumbnailRect(cell, GridView, 1, fyne.NewSize(256, 128)) // 2:1 landscape
	if size.Width != box.Width || size.Height != box.Height/2 {
		t.Fatalf("landscape size = %v, want %vx%v", size, box.Width, box.Height/2)
	}
	if pos.X != boxPos.X || pos.Y+size.Height != boxPos.Y+box.Height {
		t.Fatalf("landscape at %v, want resting on the bottom of %v", pos, boxPos)
	}

	pos, size = thumbnailRect(cell, GridView, 1, fyne.NewSize(128, 256)) // 1:2 portrait
	if size.Height != box.Height || size.Width != box.Width/2 {
		t.Fatalf("portrait size = %v", size)
	}
	if pos.X+size.Width/2 != boxPos.X+box.Width/2 {
		t.Fatalf("portrait not centred: %v", pos)
	}

	// A small image keeps its own size rather than being blown up.
	pos, size = thumbnailRect(cell, GridView, 1, fyne.NewSize(24, 16))
	if size != fyne.NewSize(24, 16) {
		t.Fatalf("small image size = %v, want 24x16", size)
	}
	if pos.X+12 != boxPos.X+box.Width/2 || pos.Y+16 != boxPos.Y+box.Height {
		t.Fatalf("small image at %v, want bottom centre of %v", pos, boxPos)
	}

	// Folder art (no pixel size) fills the icon square.
	if p, s := thumbnailRect(cell, GridView, 1, fyne.Size{}); p != boxPos || s != box {
		t.Fatalf("folder art rect = %v %v, want the icon square", p, s)
	}
}
