package dialog

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/storage"
)

func TestThumbnailManager_GenerateCacheKey(t *testing.T) {
	tm := &ThumbnailManager{}

	// Create a dummy file
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "test.mp4")
	_ = os.WriteFile(filePath, make([]byte, 100*1024), 0o644)

	key1, err := tm.generateCacheKey(filePath)
	if err != nil {
		t.Fatalf("Failed to generate key: %v", err)
	}

	// Same file, same time -> same key
	key2, err := tm.generateCacheKey(filePath)
	if err != nil {
		t.Fatalf("Failed to generate key2: %v", err)
	}

	if key1 != key2 {
		t.Errorf("Keys should be identical for same file: %s != %s", key1, key2)
	}

	// Modify modification time -> different key
	time.Sleep(10 * time.Millisecond)
	now := time.Now()
	_ = os.Chtimes(filePath, now, now)

	key3, err := tm.generateCacheKey(filePath)
	if err != nil {
		t.Fatalf("Failed to generate key3: %v", err)
	}

	if key3 == key1 {
		t.Error("Key should change when modification time changes")
	}

	// Change the size -> different key
	if err := os.WriteFile(filePath, make([]byte, 50*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filePath, now, now) // keep the mtime to isolate the size change
	key4, err := tm.generateCacheKey(filePath)
	if err != nil {
		t.Fatalf("Failed to generate key4: %v", err)
	}
	if key4 == key3 {
		t.Error("Key should change when the size changes")
	}

	// Rewrite content in place with the same size and mtime -> same key. The
	// key is built from metadata only, so no file content is read to look a
	// thumbnail up; this edge case is deliberately not detected.
	f, _ := os.OpenFile(filePath, os.O_WRONLY, 0o644)
	f.Write([]byte("change"))
	f.Close()
	_ = os.Chtimes(filePath, now, now)
	key5, err := tm.generateCacheKey(filePath)
	if err != nil {
		t.Fatalf("Failed to generate key5: %v", err)
	}
	if key5 != key4 {
		t.Error("Key should depend on metadata only")
	}

	// Another path with identical metadata -> different key
	other := filepath.Join(tmpDir, "other.mp4")
	if err := os.WriteFile(other, make([]byte, 50*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(other, now, now)
	key6, err := tm.generateCacheKey(other)
	if err != nil {
		t.Fatalf("Failed to generate key6: %v", err)
	}
	if key6 == key4 {
		t.Error("Key should include the path")
	}
}

func TestThumbnailManager_CleanupCache(t *testing.T) {
	tmpDir := t.TempDir()
	tm := &ThumbnailManager{
		cacheDir: tmpDir,
	}

	// Temporarily lower limits
	oldSize := MaxCacheSize
	oldFiles := MaxCacheFiles
	MaxCacheSize = 100 // tiny limit
	MaxCacheFiles = 5  // tiny limit
	defer func() {
		MaxCacheSize = oldSize
		MaxCacheFiles = oldFiles
	}()

	// Create 10 files
	for i := 0; i < 10; i++ {
		path := filepath.Join(tmpDir, string(rune('a'+i))+".jpg")
		_ = os.WriteFile(path, []byte("fake image data"), 0o644)
		// Cache file mtime is the app-maintained last access time (oldest first).
		mtime := time.Now().Add(time.Duration(i-100) * time.Minute)
		_ = os.Chtimes(path, mtime, mtime)
	}

	tm.cleanupCache()

	// Verify that we are under or equal to the 80% watermark of MaxCacheFiles (which is 4)
	files, _ := os.ReadDir(tmpDir)
	if len(files) > 4 {
		t.Errorf("Cleanup failed to evict enough files. Got %d, expected <= 4", len(files))
	}

	// Verify that the files remaining are the most recently accessed ones.
	// The access times were a.jpg (oldest) ... j.jpg (newest).
	// Remaining should be g.jpg, h.jpg, i.jpg, j.jpg (or similar)
	for _, f := range files {
		if f.Name() < "g.jpg" {
			t.Errorf("Cleanup deleted newest file or kept oldest: %s", f.Name())
		}
	}
}

func TestThumbnailManager_CleanupCacheUsesLastAccessTime(t *testing.T) {
	tmpDir := t.TempDir()
	tm := &ThumbnailManager{
		cacheDir: tmpDir,
	}

	oldSize := MaxCacheSize
	oldFiles := MaxCacheFiles
	MaxCacheSize = 1024 * 1024
	MaxCacheFiles = 3
	defer func() {
		MaxCacheSize = oldSize
		MaxCacheFiles = oldFiles
	}()

	base := time.Now().Add(-time.Hour)
	for i, name := range []string{"a.jpg", "b.jpg", "c.jpg", "d.jpg"} {
		path := filepath.Join(tmpDir, name)
		_ = os.WriteFile(path, []byte("fake image data"), 0o644)
		accessed := base.Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(path, accessed, accessed)
	}

	tm.markCacheAccessed(filepath.Join(tmpDir, "a.jpg"))
	tm.cleanupCache()

	files, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}

	remaining := make(map[string]bool, len(files))
	for _, f := range files {
		remaining[f.Name()] = true
	}

	if len(remaining) > 2 {
		t.Fatalf("cleanup should reduce to the 80%% watermark of 2 files, got %d", len(remaining))
	}
	if !remaining["a.jpg"] {
		t.Fatalf("recently accessed cache file was evicted; remaining files: %v", remaining)
	}
}

func TestThumbnailManager_LoadCachedHitsDiskOnly(t *testing.T) {
	tmpDir := t.TempDir()
	tm := &ThumbnailManager{
		cacheDir: tmpDir,
	}

	sourcePath := filepath.Join(tmpDir, "source.jpg")
	if err := os.WriteFile(sourcePath, []byte("source content"), 0o644); err != nil {
		t.Fatalf("WriteFile source failed: %v", err)
	}

	key, err := tm.generateCacheKey(sourcePath)
	if err != nil {
		t.Fatalf("generateCacheKey failed: %v", err)
	}

	cachePath := filepath.Join(tmpDir, key+".jpg")
	cacheFile, err := os.Create(cachePath)
	if err != nil {
		t.Fatalf("Create cache file failed: %v", err)
	}
	cacheImg := image.NewRGBA(image.Rect(0, 0, 2, 2))
	cacheImg.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := jpeg.Encode(cacheFile, cacheImg, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("Encode cache file failed: %v", err)
	}
	if err := cacheFile.Close(); err != nil {
		t.Fatalf("Close cache file failed: %v", err)
	}

	oldAccess := time.Now().Add(-time.Hour)
	if err := os.Chtimes(cachePath, oldAccess, oldAccess); err != nil {
		t.Fatalf("Chtimes cache file failed: %v", err)
	}

	var got *canvas.Image
	tm.LoadCached(storage.NewFileURI(sourcePath), func(img *canvas.Image) {
		got = img
	})
	if got == nil || got.Image == nil {
		t.Fatal("LoadCached should return the disk-cached thumbnail")
	}

	info, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("Stat cache file failed: %v", err)
	}
	if !info.ModTime().After(oldAccess) {
		t.Fatalf("LoadCached should update cache access time, got %s, want after %s", info.ModTime(), oldAccess)
	}

	missingSource := filepath.Join(tmpDir, "missing.jpg")
	if err := os.WriteFile(missingSource, []byte("missing cache content"), 0o644); err != nil {
		t.Fatalf("WriteFile missing source failed: %v", err)
	}
	calledOnMiss := false
	tm.LoadCached(storage.NewFileURI(missingSource), func(img *canvas.Image) {
		calledOnMiss = true
	})
	if calledOnMiss {
		t.Fatal("LoadCached should not call back or generate on cache miss")
	}
}

func TestThumbnailManager_CleanupCacheHandlesPNGAndStaleTemps(t *testing.T) {
	tmpDir := t.TempDir()
	tm := &ThumbnailManager{cacheDir: tmpDir}

	oldSize, oldFiles := MaxCacheSize, MaxCacheFiles
	MaxCacheSize, MaxCacheFiles = 1<<20, 2
	defer func() { MaxCacheSize, MaxCacheFiles = oldSize, oldFiles }()

	base := time.Now().Add(-2 * time.Hour)
	for i, name := range []string{"old.png", "older.jpg", "new.png", "stale.tmp", "fresh.tmp"} {
		path := filepath.Join(tmpDir, name)
		_ = os.WriteFile(path, []byte("data"), 0o644)
		at := base.Add(time.Duration(i) * time.Minute)
		if name == "new.png" || name == "fresh.tmp" {
			at = time.Now()
		}
		_ = os.Chtimes(path, at, at)
	}

	tm.cleanupCache()

	remaining := map[string]bool{}
	files, _ := os.ReadDir(tmpDir)
	for _, f := range files {
		remaining[f.Name()] = true
	}
	// Three thumbnails exceed the 2-file limit: the oldest go, PNGs count.
	if !remaining["new.png"] || remaining["old.png"] {
		t.Fatalf("PNG thumbnails not evicted by age: %v", remaining)
	}
	// A crashed write's temporary file is removed once it is old; one that
	// may still be in progress is left alone.
	if remaining["stale.tmp"] || !remaining["fresh.tmp"] {
		t.Fatalf("temporary files handled wrongly: %v", remaining)
	}
}

func TestRemoveLegacyCache_OnlyRemovesOldThumbnails(t *testing.T) {
	root := t.TempDir()
	legacy := strings.Repeat("ab", 32) + ".jpg"
	// The upper-case name differs from legacy by more than case, so it is a
	// separate file on case-insensitive file systems too (macOS, Windows).
	keep := []string{"notes.jpg", strings.Repeat("CD", 32) + ".jpg", strings.Repeat("ab", 32) + ".png"}
	for _, name := range append([]string{legacy}, keep...) {
		_ = os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644)
	}
	current := filepath.Join(root, "thumbnails-"+thumbnailCacheVersion)
	_ = os.MkdirAll(current, 0o755)
	_ = os.WriteFile(filepath.Join(current, legacy), []byte("x"), 0o644)

	removeLegacyCache(root)

	if _, err := os.Stat(filepath.Join(root, legacy)); !os.IsNotExist(err) {
		t.Fatal("legacy thumbnail not removed")
	}
	for _, name := range keep {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatalf("%s removed: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(current, legacy)); err != nil {
		t.Fatal("current cache touched")
	}
}
