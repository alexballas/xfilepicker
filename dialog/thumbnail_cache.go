package dialog

import (
	"bufio"
	"container/list"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// MaxMemoryCacheBytes bounds the decoded thumbnails kept in memory for
// zero-delay rendering. Each thumbnail costs width*height*4 bytes (256KB at
// most), so the default holds a few hundred of them.
var MaxMemoryCacheBytes int64 = 64 << 20

// thumbStamp identifies one version of a file: a thumbnail made for it is
// valid for as long as the size and modification time are unchanged.
type thumbStamp struct {
	path string
	size int64
	mod  int64 // modification time, UnixNano
}

func stampOf(path string, info os.FileInfo) thumbStamp {
	return thumbStamp{path: path, size: info.Size(), mod: info.ModTime().UnixNano()}
}

// thumbLRU is the in-memory thumbnail cache: a byte-bounded LRU keyed by file
// version, with a secondary index from path to its newest version so callers
// without file metadata (Request, and cells whose entry has no stat) still
// get a synchronous hit. The zero value is ready to use.
type thumbLRU struct {
	mu     sync.Mutex
	order  list.List // *thumbEntry, most recently used first
	byKey  map[thumbStamp]*list.Element
	latest map[string]thumbStamp
	bytes  int64
	budget int64 // overrides MaxMemoryCacheBytes when > 0 (tests)
}

type thumbEntry struct {
	stamp thumbStamp
	img   image.Image
	cost  int64
}

func thumbCost(img image.Image) int64 {
	b := img.Bounds()
	return int64(b.Dx()) * int64(b.Dy()) * 4
}

func (c *thumbLRU) limit() int64 {
	if c.budget > 0 {
		return c.budget
	}
	return MaxMemoryCacheBytes
}

// get returns the thumbnail for exactly this file version and marks it used.
func (c *thumbLRU) get(s thumbStamp) image.Image {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byKey[s]
	if !ok {
		return nil
	}
	c.order.MoveToFront(el)
	return el.Value.(*thumbEntry).img
}

// newest returns the thumbnail of the most recently cached version of path.
func (c *thumbLRU) newest(path string) image.Image {
	c.mu.Lock()
	s, ok := c.latest[path]
	c.mu.Unlock()
	if !ok {
		return nil
	}
	return c.get(s)
}

// lookup returns the cached thumbnail for path. With a known version (want
// has a path) only that version matches; otherwise the newest one does.
func (c *thumbLRU) lookup(path string, want thumbStamp) image.Image {
	if want.path == "" {
		return c.newest(path)
	}
	return c.get(want)
}

// put caches img for s, replacing any older version of the same file, and
// evicts least recently used thumbnails until the cache fits its budget.
func (c *thumbLRU) put(s thumbStamp, img image.Image) {
	cost := thumbCost(img)
	c.mu.Lock()
	defer c.mu.Unlock()
	if cost > c.limit() {
		return
	}
	if c.byKey == nil {
		c.byKey = make(map[thumbStamp]*list.Element)
		c.latest = make(map[string]thumbStamp)
	}
	if old, ok := c.latest[s.path]; ok && old != s {
		c.remove(c.byKey[old])
	}
	if el, ok := c.byKey[s]; ok {
		c.remove(el)
	}
	c.byKey[s] = c.order.PushFront(&thumbEntry{stamp: s, img: img, cost: cost})
	c.latest[s.path] = s
	c.bytes += cost
	for c.bytes > c.limit() {
		c.remove(c.order.Back())
	}
}

func (c *thumbLRU) remove(el *list.Element) {
	if el == nil {
		return
	}
	e := c.order.Remove(el).(*thumbEntry)
	delete(c.byKey, e.stamp)
	if c.latest[e.stamp.path] == e.stamp {
		delete(c.latest, e.stamp.path)
	}
	c.bytes -= e.cost
}

// diskCacheExts are the encodings a disk thumbnail may have: JPEG for opaque
// images, PNG for ones that need their alpha channel.
var diskCacheExts = []string{".jpg", ".png"}

func loadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	img, _, err := image.Decode(bufio.NewReader(f))
	return img, err
}

// loadDiskCache returns the disk-cached thumbnail for key, or nil.
func (m *ThumbnailManager) loadDiskCache(key string) image.Image {
	if m.cacheDir == "" {
		return nil
	}
	for _, ext := range diskCacheExts {
		cachePath := filepath.Join(m.cacheDir, key+ext)
		img, err := loadImage(cachePath)
		if err != nil {
			continue
		}
		markCacheAccessed(cachePath)
		return toRGBA(img)
	}
	return nil
}

// writeDiskCache stores img under key. It writes a temporary file and renames
// it into place, so a crash or a concurrent reader never sees a partial file.
func (m *ThumbnailManager) writeDiskCache(key string, img *image.RGBA) {
	if m.cacheDir == "" {
		return
	}
	if err := os.MkdirAll(m.cacheDir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(m.cacheDir, key+"-*.tmp")
	if err != nil {
		return
	}
	ext := ".jpg"
	if img.Opaque() {
		err = jpeg.Encode(tmp, img, &jpeg.Options{Quality: 82})
	} else {
		ext = ".png"
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(tmp, img)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(m.cacheDir, key+ext))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
}

func markCacheAccessed(cachePath string) {
	// Do not rely on filesystem atime: it is often disabled, rounded, or delayed
	// across platforms. Cache file mtime is app-owned and represents last access.
	now := time.Now()
	_ = os.Chtimes(cachePath, now, now)
}

// staleTempAge is how old a leftover temporary cache file must be before
// cleanupCache treats it as abandoned by a crashed write.
const staleTempAge = time.Hour

// cleanupCache trims the disk cache to MaxCacheSize and MaxCacheFiles,
// evicting the least recently accessed thumbnails first.
func (m *ThumbnailManager) cleanupCache() {
	if m.cacheDir == "" {
		return
	}

	files, err := os.ReadDir(m.cacheDir)
	if err != nil {
		return
	}

	type fileInfo struct {
		name string
		size int64
		time time.Time
	}

	var cachedFiles []fileInfo
	var totalSize int64

	for _, f := range files {
		if f.IsDir() {
			continue
		}
		info, err := f.Info()
		if err != nil {
			continue
		}
		ext := filepath.Ext(f.Name())
		if ext == ".tmp" {
			if time.Since(info.ModTime()) > staleTempAge {
				_ = os.Remove(filepath.Join(m.cacheDir, f.Name()))
			}
			continue
		}
		if !slices.Contains(diskCacheExts, ext) {
			continue
		}
		cachedFiles = append(cachedFiles, fileInfo{
			name: f.Name(),
			size: info.Size(),
			time: info.ModTime(),
		})
		totalSize += info.Size()
	}

	if totalSize <= MaxCacheSize && len(cachedFiles) <= MaxCacheFiles {
		return
	}

	// LRU: Sort by app-maintained last access time ascending (oldest first).
	sort.Slice(cachedFiles, func(i, j int) bool {
		return cachedFiles[i].time.Before(cachedFiles[j].time)
	})

	remaining := len(cachedFiles)
	for _, f := range cachedFiles {
		if totalSize <= int64(float64(MaxCacheSize)*0.8) && remaining <= int(float64(MaxCacheFiles)*0.8) {
			break
		}
		_ = os.Remove(filepath.Join(m.cacheDir, f.name))
		totalSize -= f.size
		remaining--
	}
}

// removeLegacyCache deletes thumbnails written by the first cache format
// (128px letterboxed JPEGs named by a SHA256 hex key directly in root). Their
// keys can no longer be produced, so they would only waste space until the
// size limit evicted them.
func removeLegacyCache(root string) {
	files, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, f := range files {
		name := f.Name()
		if f.IsDir() || !isLegacyCacheName(name) {
			continue
		}
		_ = os.Remove(filepath.Join(root, name))
	}
}

func isLegacyCacheName(name string) bool {
	key, ok := strings.CutSuffix(name, ".jpg")
	if !ok || len(key) != 64 {
		return false
	}
	for _, r := range key {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// toRGBA returns img as an *image.RGBA, converting it if needed, so cached
// thumbnails have a uniform, cheaply painted format.
func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}
