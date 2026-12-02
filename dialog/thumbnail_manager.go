package dialog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
)

const (
	// thumbnailCacheVersion is part of every disk cache key and names the
	// cache folder; bump it whenever the thumbnail format changes.
	thumbnailCacheVersion = "v2"

	// thumbnailFailureTTL is how long a file whose thumbnail could not be
	// made is left alone before trying again (unless it changes).
	thumbnailFailureTTL = 10 * time.Minute

	// maxQueuedThumbnails caps the queue for callers that never cancel
	// (Load). The dialog cancels requests for cells that scroll away, so its
	// queue stays at about the number of visible cells.
	maxQueuedThumbnails = 256
)

// thumbCallback receives a finished thumbnail. fromMemory is true when it
// came synchronously from the memory cache, inside Request.
type thumbCallback func(img image.Image, fromMemory bool)

// thumbJob is one queued or running thumbnail, shared by every request for
// the same path so the file is only decoded once.
type thumbJob struct {
	path   string
	subs   map[uint64]thumbCallback
	queued bool // on the stack, not yet picked up by a worker
}

// ThumbnailManager generates thumbnails for images, videos and audio files
// on a pool of background workers, with an in-memory LRU in front of a disk
// cache. Requests are deduplicated per file, served newest first and dropped
// when every requester has cancelled.
type ThumbnailManager struct {
	memory thumbLRU

	reqLock sync.Mutex
	reqCond *sync.Cond
	pending map[string]*thumbJob // queued and running jobs by path
	stack   []*thumbJob          // queued jobs, newest last
	nextSub uint64
	failed  map[string]time.Time // disk key → when making its thumbnail failed

	startOnce   sync.Once
	workerCount int              // 0: min(4, GOMAXPROCS)
	now         func() time.Time // nil: time.Now
	// decode, when set, replaces reading the source file (tests).
	decode func(path string) (image.Image, error)

	ffmpegPath    atomic.Pointer[string] // configured path; "" or nil: look up "ffmpeg"
	ffmpegTimeout time.Duration          // 0: defaultFFmpegTimeout
	lookOnce      sync.Once
	lookPath      string

	sidecarLock sync.Mutex
	sidecars    map[string]sidecarState // audio artwork per folder

	cacheDir string
}

var (
	MaxCacheSize  int64 = 500 * 1024 * 1024 // 500MB
	MaxCacheFiles int   = 20000
)

var (
	instance *ThumbnailManager
	once     sync.Once
)

// SetFFmpegPath sets the ffmpeg executable used for video thumbnails and
// remembers it in the app preferences. An empty path means "ffmpeg" on PATH.
func SetFFmpegPath(path string) {
	fyne.CurrentApp().Preferences().SetString(ffmpegPathKey, path)
	m := GetThumbnailManager()
	m.ffmpegPath.Store(&path)
	// Videos that failed without ffmpeg deserve another try right away.
	m.reqLock.Lock()
	m.failed = nil
	m.reqLock.Unlock()
}

func GetThumbnailManager() *ThumbnailManager {
	once.Do(func() {
		m := &ThumbnailManager{}
		ffmpeg := fyne.CurrentApp().Preferences().String(ffmpegPathKey)
		m.ffmpegPath.Store(&ffmpeg)

		if userCache, err := os.UserCacheDir(); err == nil {
			root := filepath.Join(userCache, "xfilepicker")
			m.cacheDir = filepath.Join(root, "thumbnails-"+thumbnailCacheVersion)
			go func() {
				removeLegacyCache(root)
				m.cleanupCache()
			}()
		}
		instance = m
	})
	return instance
}

// start initialises the request queue and launches the workers, once.
func (m *ThumbnailManager) start() {
	m.startOnce.Do(func() {
		m.reqLock.Lock()
		m.reqCond = sync.NewCond(&m.reqLock)
		m.pending = make(map[string]*thumbJob)
		m.reqLock.Unlock()

		n := m.workerCount
		if n <= 0 {
			n = min(4, runtime.GOMAXPROCS(0))
		}
		for range n {
			go m.worker()
		}
	})
}

// Request asks for the thumbnail of uri. A memory cache hit calls cb before
// Request returns, with fromMemory set. Otherwise cb is called from a worker
// goroutine once the thumbnail is ready (callers updating widgets must use
// fyne.Do), and never if it cannot be made. Calling cancel withdraws the
// request; a job nobody wants any more is skipped. Unsupported URIs never
// call back.
func (m *ThumbnailManager) Request(uri fyne.URI, cb func(img image.Image, fromMemory bool)) (cancel func()) {
	path, ok := supportedThumbnailPath(uri)
	if !ok || cb == nil {
		return func() {}
	}
	return m.request(path, thumbStamp{}, cb)
}

// request is Request for a path whose version may already be known (want),
// so a memory hit can be checked against it without touching the disk.
func (m *ThumbnailManager) request(path string, want thumbStamp, cb thumbCallback) (cancel func()) {
	if img := m.memory.lookup(path, want); img != nil {
		cb(img, true)
		return func() {}
	}

	m.start()
	m.reqLock.Lock()
	defer m.reqLock.Unlock()

	job := m.pending[path]
	if job == nil {
		job = &thumbJob{path: path, subs: make(map[uint64]thumbCallback, 1)}
		m.pending[path] = job
		m.push(job)
		m.reqCond.Signal()
	} else if job.queued {
		// Asked for again: it is wanted now, so serve it next.
		m.unqueue(job)
		m.push(job)
	}
	m.nextSub++
	id := m.nextSub
	job.subs[id] = cb
	return func() { m.cancel(job, id) }
}

// push queues job on top of the stack, dropping the oldest queued job when
// the queue is full.
func (m *ThumbnailManager) push(job *thumbJob) {
	if len(m.stack) >= maxQueuedThumbnails {
		m.drop(m.stack[0])
	}
	job.queued = true
	m.stack = append(m.stack, job)
}

// unqueue takes a queued job off the stack.
func (m *ThumbnailManager) unqueue(job *thumbJob) {
	if i := slices.Index(m.stack, job); i >= 0 {
		m.stack = slices.Delete(m.stack, i, i+1)
	}
	job.queued = false
}

// retire removes job from pending unless a newer job for its path took its
// place. Call it with reqLock held.
func (m *ThumbnailManager) retire(job *thumbJob) {
	if m.pending[job.path] == job {
		delete(m.pending, job.path)
	}
}

// drop forgets a queued job entirely; its callbacks will never be called.
func (m *ThumbnailManager) drop(job *thumbJob) {
	m.unqueue(job)
	m.retire(job)
}

func (m *ThumbnailManager) cancel(job *thumbJob, id uint64) {
	m.reqLock.Lock()
	defer m.reqLock.Unlock()
	if _, ok := job.subs[id]; !ok {
		return
	}
	delete(job.subs, id)
	// A running job notices it is unwanted at its next checkpoint.
	if len(job.subs) == 0 && job.queued {
		m.drop(job)
	}
}

// CancelPending drops every queued request, whoever made it: their callbacks
// are never called. Jobs already being worked on finish. The dialogs do not
// use it; they cancel their own requests.
func (m *ThumbnailManager) CancelPending() {
	m.reqLock.Lock()
	defer m.reqLock.Unlock()
	for len(m.stack) > 0 {
		m.drop(m.stack[len(m.stack)-1])
	}
}

// next blocks until a job is queued and takes the newest one.
func (m *ThumbnailManager) next() *thumbJob {
	m.reqLock.Lock()
	defer m.reqLock.Unlock()
	for len(m.stack) == 0 {
		m.reqCond.Wait()
	}
	job := m.stack[len(m.stack)-1]
	m.stack = m.stack[:len(m.stack)-1]
	job.queued = false
	return job
}

func (m *ThumbnailManager) worker() {
	for {
		job := m.next()
		img, save := m.run(job)
		m.finish(job, img)
		if save != nil {
			save()
		}
	}
}

// run makes the thumbnail for job, from the memory cache, the disk cache or
// the source file. It returns nil on failure or when nobody wants it any more.
// A newly made thumbnail comes with save, which writes it to the disk cache;
// the worker calls it after delivering, so the cell paints sooner. (A request
// arriving in between hits the memory cache, which is filled first.)
func (m *ThumbnailManager) run(job *thumbJob) (img image.Image, save func()) {
	info, err := os.Stat(job.path)
	if err != nil {
		return nil, nil
	}
	stamp := stampOf(job.path, info)
	if img := m.memory.get(stamp); img != nil {
		return img, nil
	}
	if !m.wanted(job) {
		return nil, nil
	}

	key, sidecars := m.cacheKey(job.path, info)
	if m.failedRecently(key) {
		return nil, nil
	}
	if img := m.loadDiskCache(key); img != nil {
		m.memory.put(stamp, img)
		return img, nil
	}
	if !m.wanted(job) {
		return nil, nil
	}

	thumb, err := m.renderThumbnail(job.path, info.Size(), sidecars)
	if err != nil {
		m.markFailed(key)
		return nil, nil
	}
	m.memory.put(stamp, thumb)
	return thumb, func() { m.writeDiskCache(key, thumb) }
}

// wanted reports whether job still has a requester. An unwanted job is
// retired from pending in the same critical section, so a request arriving
// while the worker abandons it starts a fresh job instead of joining one that
// will deliver nothing.
func (m *ThumbnailManager) wanted(job *thumbJob) bool {
	m.reqLock.Lock()
	defer m.reqLock.Unlock()
	if len(job.subs) > 0 {
		return true
	}
	m.retire(job)
	return false
}

// finish retires job and hands img to its requesters, outside the lock.
func (m *ThumbnailManager) finish(job *thumbJob, img image.Image) {
	m.reqLock.Lock()
	subs := job.subs
	job.subs = nil
	m.retire(job)
	m.reqLock.Unlock()

	if img == nil {
		return
	}
	for _, cb := range subs {
		cb(img, false)
	}
}

func (m *ThumbnailManager) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *ThumbnailManager) failedRecently(key string) bool {
	m.reqLock.Lock()
	defer m.reqLock.Unlock()
	at, ok := m.failed[key]
	return ok && m.clock().Sub(at) < thumbnailFailureTTL
}

func (m *ThumbnailManager) markFailed(key string) {
	m.reqLock.Lock()
	defer m.reqLock.Unlock()
	now := m.clock()
	if m.failed == nil {
		m.failed = make(map[string]time.Time)
	}
	if len(m.failed) >= 1024 {
		for k, at := range m.failed {
			if now.Sub(at) >= thumbnailFailureTTL {
				delete(m.failed, k)
			}
		}
	}
	m.failed[key] = now
}

// newThumbnailImage wraps a thumbnail for the *canvas.Image based API.
func newThumbnailImage(img image.Image) *canvas.Image {
	c := canvas.NewImageFromImage(img)
	c.FillMode = canvas.ImageFillContain
	return c
}

// LoadMemoryOnly retrieves a thumbnail from memory cache only.
// Returns nil if not in memory.
func (m *ThumbnailManager) LoadMemoryOnly(path string) *canvas.Image {
	if img := m.memory.newest(path); img != nil {
		return newThumbnailImage(img)
	}
	return nil
}

// LoadCached retrieves a thumbnail from memory or disk cache without generating
// one on miss. The callback is only called on cache hit, before LoadCached
// returns. It reads the disk, so call it off the UI thread.
func (m *ThumbnailManager) LoadCached(uri fyne.URI, callback func(*canvas.Image)) {
	path, ok := supportedThumbnailPath(uri)
	if !ok {
		return
	}
	if img := m.memory.newest(path); img != nil {
		callback(newThumbnailImage(img))
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	key, _ := m.cacheKey(path, info)
	if img := m.loadDiskCache(key); img != nil {
		m.memory.put(stampOf(path, info), img)
		callback(newThumbnailImage(img))
	}
}

// Load retrieves a thumbnail, generating it on a background worker when it is
// not cached. The callback runs on the worker goroutine (or synchronously on
// a memory hit) and is not called when no thumbnail can be made.
func (m *ThumbnailManager) Load(uri fyne.URI, callback func(*canvas.Image)) {
	m.Request(uri, func(img image.Image, _ bool) {
		callback(newThumbnailImage(img))
	})
}

// PrewarmDirectory used to preload disk thumbnails into memory.
//
// Deprecated: the memory LRU and the workers' inline disk lookup make cached
// thumbnails appear without prewarming; this is a no-op.
func (m *ThumbnailManager) PrewarmDirectory(uris []fyne.URI) {}

func supportedThumbnailPath(uri fyne.URI) (string, bool) {
	if uri == nil || uri.Scheme() != "file" {
		return "", false
	}

	path := osPath(uri) // \\server\share\... for a network share
	ext := strings.ToLower(filepath.Ext(path))
	if !isSupportedImage(ext) && !isSupportedVideo(ext) && !isSupportedAudio(ext) {
		return "", false
	}
	return path, true
}

// cacheKey derives the disk cache key from metadata alone: the absolute path,
// size and modification time, plus the thumbnail format. Reading content
// would cost a disk read per file just to look a thumbnail up; an in-place
// rewrite that keeps both size and mtime is not detected. For audio files
// the key also covers the folder's artwork sidecars, which are returned for
// reuse when the thumbnail has to be made.
func (m *ThumbnailManager) cacheKey(path string, info os.FileInfo) (string, []audioArtworkCandidate) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		absPath = path
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%d\x00%s\x00%d", absPath, info.Size(), info.ModTime().UnixNano(), thumbnailCacheVersion, thumbnailSize)

	var sidecars []audioArtworkCandidate
	if isSupportedAudio(strings.ToLower(filepath.Ext(absPath))) {
		var sig string
		sig, sidecars = m.audioSidecars(filepath.Dir(absPath))
		h.Write([]byte{0})
		h.Write([]byte(sig))
	}
	return hex.EncodeToString(h.Sum(nil)), sidecars
}

// sidecarState is the memoised artwork scan of one folder.
type sidecarState struct {
	dirMod     int64 // folder mtime when scanned
	sig        string
	candidates []audioArtworkCandidate
}

const (
	// maxSidecarDirs bounds the folder memo; it is simply reset when full.
	maxSidecarDirs = 128
	// sidecarSettle is how long a folder must be unchanged before its
	// artwork scan is memoised.
	sidecarSettle = 3 * time.Second
)

// audioSidecars returns a signature of the artwork images in dir (names,
// sizes and mtimes) and the candidates themselves. The scan is memoised per
// folder and repeated only when the folder's mtime changes, which happens
// when artwork is added, removed or renamed (not when a file is rewritten in
// place). Folders changed in the last few seconds are scanned every time.
func (m *ThumbnailManager) audioSidecars(dir string) (string, []audioArtworkCandidate) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", nil
	}
	dirMod := info.ModTime().UnixNano()

	m.sidecarLock.Lock()
	s, ok := m.sidecars[dir]
	m.sidecarLock.Unlock()
	if ok && s.dirMod == dirMod {
		return s.sig, s.candidates
	}

	candidates, _ := scanAudioArtwork(dir)
	h := sha256.New()
	for _, c := range candidates {
		fmt.Fprintf(h, "%s\x00%d\x00%d\x00", c.name, c.size, c.mod)
	}
	s = sidecarState{dirMod: dirMod, sig: hex.EncodeToString(h.Sum(nil)), candidates: candidates}
	if m.clock().Sub(info.ModTime()) < sidecarSettle {
		// Timestamps are coarse (from a few ms up to 2s, depending on the
		// file system), so a folder changed this recently could change
		// again without its mtime moving. Only settled folders are memoised.
		return s.sig, s.candidates
	}

	m.sidecarLock.Lock()
	if m.sidecars == nil || len(m.sidecars) >= maxSidecarDirs {
		m.sidecars = make(map[string]sidecarState)
	}
	m.sidecars[dir] = s
	m.sidecarLock.Unlock()
	return s.sig, s.candidates
}
