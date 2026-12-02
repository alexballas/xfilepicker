package dialog

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

func entriesByName(entries []*fileEntry) map[string]*fileEntry {
	m := make(map[string]*fileEntry, len(entries))
	for _, e := range entries {
		m[e.name] = e
	}
	return m
}

func TestListDirectory_ClassifiesEntries(t *testing.T) {
	test.NewTempApp(t)
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root := makeTree(t, "sub/", "doc.txt", ".hidden", "image.png")
	if err := os.WriteFile(filepath.Join(root, "doc.txt"), make([]byte, 1234), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "link-to-sub")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}

	snap, err := listDirectory(listerFor(t, root), listOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if snap.total != 6 || snap.hiddenCount != 1 || snap.filteredOut != 0 {
		t.Fatalf("counts: total=%d hidden=%d filtered=%d, want 6/1/0", snap.total, snap.hiddenCount, snap.filteredOut)
	}
	got := entriesByName(snap.entries)
	if len(got) != 5 || got[".hidden"] != nil {
		t.Fatalf("hidden entries must be left out, got %v", got)
	}

	if e := got["sub"]; !e.isDir || e.ext != "" {
		t.Fatalf("sub should be a folder without a kind extension: %+v", e)
	}
	if e := got["doc.txt"]; e.isDir || e.size != 1234 || !e.hasInfo || e.ext != ".txt" || e.mimeMain != "text" {
		t.Fatalf("doc.txt metadata wrong: %+v", e)
	}
	if e := got["image.png"]; e.mimeMain != "image" {
		t.Fatalf("image.png should be an image, got %q", e.mimeMain)
	}
	if e := got["link-to-sub"]; !e.isDir || !e.isLink || e.brokenLink {
		t.Fatalf("a symlink to a folder is a folder: %+v", e)
	}
	if e := got["dangling"]; e.isDir || !e.isLink || !e.brokenLink {
		t.Fatalf("a dangling symlink is a broken file: %+v", e)
	}
	if e := got["doc.txt"]; e.uri.String() != storage.NewFileURI(filepath.Join(root, "doc.txt")).String() || e.key != e.uri.String() {
		t.Fatalf("entry URI/key wrong: %v %q", e.uri, e.key)
	}

	// The snapshot names the listed folder (the path bar builds its crumbs
	// from it without I/O; see pathSegments).
	if snap.dir == nil || nativePath(snap.dir) != root {
		t.Fatalf("snapshot should name the listed folder, got %v", snap.dir)
	}

	snap, _ = listDirectory(listerFor(t, root), listOptions{showHidden: true})
	if snap.hiddenCount != 0 || entriesByName(snap.entries)[".hidden"] == nil {
		t.Fatal("showHidden should list dotfiles")
	}

	snap, _ = listDirectory(listerFor(t, root), listOptions{foldersOnly: true})
	for _, e := range snap.entries {
		if e.inert == e.isDir {
			t.Fatalf("folder mode lists files muted and folders usable: %s dir=%v inert=%v", e.name, e.isDir, e.inert)
		}
	}
	if snap.filteredOut != 0 {
		t.Fatalf("files skipped by folder mode are not filtered out, got %d", snap.filteredOut)
	}

	snap, _ = listDirectory(listerFor(t, root), listOptions{filter: storage.NewExtensionFileFilter([]string{".png"})})
	names := entriesByName(snap.entries)
	if names["image.png"] == nil || names["doc.txt"] != nil || names["sub"] == nil {
		t.Fatalf("the type filter keeps matching files and every folder, got %v", names)
	}
	if snap.filteredOut != 2 { // doc.txt and the dangling link
		t.Fatalf("filteredOut = %d, want 2", snap.filteredOut)
	}
}

func TestListDirectory_UnreadableFolder(t *testing.T) {
	test.NewTempApp(t)
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	root := makeTree(t, "locked/")
	locked := filepath.Join(root, "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	// Listed from its parent, the locked folder is still a folder (CanList
	// used to call it a file).
	snap, err := listDirectory(listerFor(t, root), listOptions{foldersOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.entries) != 1 || !snap.entries[0].isDir {
		t.Fatalf("an unreadable folder must be listed as a folder, got %+v", snap.entries)
	}

	_, err = listDirectory(storage.NewFileURI(locked), listOptions{})
	if err == nil {
		t.Fatal("listing an unreadable folder should fail")
	}
	if got := friendlyFSError(err); got != "Permission denied" {
		t.Fatalf("friendly error = %q", got)
	}
}

func TestFriendlyFSError(t *testing.T) {
	root := makeTree(t, "file.txt")
	_, err := listDirectory(storage.NewFileURI(filepath.Join(root, "nope")), listOptions{})
	if got := friendlyFSError(err); got != "Folder not found" {
		t.Fatalf("missing folder: %q", got)
	}
	if runtime.GOOS != "windows" {
		_, err = listDirectory(storage.NewFileURI(filepath.Join(root, "file.txt")), listOptions{})
		if got := friendlyFSError(err); got != "Not a folder" {
			t.Fatalf("file as folder: %q", got)
		}
	}
	if got := friendlyFSError(&os.PathError{Op: "open", Path: "/x", Err: os.ErrDeadlineExceeded}); got != "I/o timeout" {
		t.Fatalf("other errors drop the path prefix and are capitalised, got %q", got)
	}
}

func TestNaturalCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"file2", "file10", -1},
		{"file10", "file2", 1},
		{"File2", "file2", 0},
		{"a", "B", -1},
		{"img001", "img1", 1}, // equal value: fewer leading zeros first
		{"img1", "img001", -1},
		{"img1a", "img001b", -1},
		{"v1.9", "v1.10", -1},
		{"abc", "abcd", -1},
		{"", "a", -1},
		{"2026 budget", "Budget", -1},
		{"Élan", "elan", 1}, // compared by rune, not collation
	}
	for _, c := range cases {
		if got := naturalCompare(c.a, c.b); got != c.want {
			t.Errorf("naturalCompare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestKindExtension(t *testing.T) {
	cases := map[string]string{
		"photo.JPG":         ".jpg",
		"backup.tar.gz":     ".tar.gz",
		"src.TAR.XZ":        ".tar.xz",
		"notes.gz":          ".gz",
		".tar.gz":           ".gz",
		".bashrc":           "",
		"Makefile":          "",
		"archive.v2.tar.gz": ".tar.gz",
	}
	for name, want := range cases {
		if got := kindExtension(name, false); got != want {
			t.Errorf("kindExtension(%q) = %q, want %q", name, got, want)
		}
	}
	if got := kindExtension("folder.d", true); got != "" {
		t.Errorf("folders have no kind extension, got %q", got)
	}
}

func TestEntryIconURI_UsesCachedEntry(t *testing.T) {
	test.NewTempApp(t)

	// The URI does not exist on disk: the icon can only come from the entry.
	u := storage.NewFileURI("/nonexistent/xfp/folder.v2")
	icon := widget.NewFileIcon(entryIconURI{URI: u, entry: &fileEntry{uri: u, isDir: true}})
	test.WidgetRenderer(icon)
	if got := icon.URI.(fyne.URIWithIcon).Icon(); got.Name() != theme.FolderIcon().Name() {
		t.Fatalf("folder entry should use the folder icon, got %s", got.Name())
	}
	if ext := icon.URI.Extension(); ext != "" {
		t.Fatalf("folders get no extension badge, got %q", ext)
	}

	// Files get their kind's glyph, coloured by kind (see kindIcon).
	file := entryIconURI{URI: u, entry: &fileEntry{uri: u, mimeMain: "audio"}}
	if got, ok := file.Icon().(*tintedIcon); !ok || got.src.Name() != theme.Icon(theme.IconNameFileAudio).Name() {
		t.Fatalf("audio entry should use the audio icon, got %s", file.Icon().Name())
	}
	if file.Extension() != ".v2" {
		t.Fatalf("files keep their extension badge, got %q", file.Extension())
	}
}

// sortFixture lists a folder whose files have distinct sizes, kinds and
// dates, plus two folders.
func sortFixture(t *testing.T) *fileList {
	t.Helper()
	test.NewTempApp(t)
	root := makeTree(t, "zeta/", "Alpha/")
	files := []struct {
		name string
		size int
		age  time.Duration
	}{
		{"file10.txt", 300, 3 * time.Hour},
		{"file2.txt", 100, 1 * time.Hour},
		{"photo.png", 200, 2 * time.Hour},
		{"backup.tar.gz", 50, 4 * time.Hour},
	}
	now := time.Now()
	for _, f := range files {
		p := filepath.Join(root, f.name)
		if err := os.WriteFile(p, make([]byte, f.size), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(-f.age)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	snap, err := listDirectory(listerFor(t, root), listOptions{})
	if err != nil {
		t.Fatal(err)
	}
	fl := newFileList(&mockPicker{})
	fl.setEntries(snap.entries)
	return fl
}

func TestFileList_SortOrders(t *testing.T) {
	fl := sortFixture(t)

	assertFileOrder(t, fl.filtered, "Alpha", "zeta", "backup.tar.gz", "file2.txt", "file10.txt", "photo.png")

	fl.setSortOrder(sortByName, false)
	assertFileOrder(t, fl.filtered, "zeta", "Alpha", "photo.png", "file10.txt", "file2.txt", "backup.tar.gz")

	// Folders keep name order among themselves whatever the size direction.
	fl.setSortOrder(sortBySize, true)
	assertFileOrder(t, fl.filtered, "Alpha", "zeta", "backup.tar.gz", "file2.txt", "photo.png", "file10.txt")
	fl.setSortOrder(sortBySize, false)
	assertFileOrder(t, fl.filtered, "Alpha", "zeta", "file10.txt", "photo.png", "file2.txt", "backup.tar.gz")

	fl.setSortOrder(sortByKind, true)
	assertFileOrder(t, fl.filtered, "Alpha", "zeta", "photo.png", "backup.tar.gz", "file2.txt", "file10.txt")

	fl.setSortOrder(sortByDate, false)
	assertFileOrder(t, fl.filtered, fl.filtered[0].Name(), fl.filtered[1].Name(), "file2.txt", "photo.png", "file10.txt", "backup.tar.gz")

	// Folders first off: by size, folders rank below every file.
	fl.setFoldersFirst(false)
	fl.setSortOrder(sortBySize, false)
	assertFileOrder(t, fl.filtered, "file10.txt", "photo.png", "file2.txt", "backup.tar.gz", "Alpha", "zeta")
	fl.setSortOrder(sortByName, true)
	assertFileOrder(t, fl.filtered, "Alpha", "backup.tar.gz", "file2.txt", "file10.txt", "photo.png", "zeta")
}

func TestFileList_SearchRanksPrefixMatchesThenOrder(t *testing.T) {
	fl := sortFixture(t)

	// Within each group the chosen order applies, not a fixed A-Z.
	fl.setSortOrder(sortBySize, false)
	fl.setFilter("f")
	assertFileOrder(t, fl.filtered, "file10.txt", "file2.txt")

	// A name starting with the query beats the order: by name descending
	// "zeta" would come first.
	fl.setSortOrder(sortByName, false)
	fl.setFilter("a")
	assertFileOrder(t, fl.filtered, "Alpha", "zeta", "backup.tar.gz")

	// Same with folders mixed in by size, where folders rank last.
	fl.setFoldersFirst(false)
	fl.setSortOrder(sortBySize, false)
	assertFileOrder(t, fl.filtered, "Alpha", "backup.tar.gz", "zeta")
}

func TestFileOrder_FieldAndDirection(t *testing.T) {
	for _, o := range []FileSortOrder{SortNameAsc, SortNameDesc, SortSizeAsc, SortSizeDesc, SortDateAsc, SortDateDesc, SortKindAsc, SortKindDesc} {
		if got := sortOrderFor(o.field(), o.ascending()); got != o {
			t.Fatalf("round trip of %d gave %d", o, got)
		}
	}
	if SortLastModified.field() != sortByDate || SortLastModified.ascending() {
		t.Fatal("SortLastModified is date, descending")
	}
	if FileSortOrder(8).valid() || FileSortOrder(-1).valid() {
		t.Fatal("out of range orders are invalid")
	}
}

func TestSniffedURI_AnswersLikeRefyne(t *testing.T) {
	// Network entries give filters the type sniffed while listing, the way
	// refyne would have read it from the file itself.
	for _, tc := range []struct{ name, main, want string }{
		{"a.png", "image", "image/png"},
		{"blob", "application", "application/octet-stream"},
		{"README", "text", "text/plain"},
		{"fifo", "", "text/plain"},
	} {
		if got := (sniffedURI{storage.NewFileURI("/x/" + tc.name), tc.main}).MimeType(); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	text := storage.NewMimeTypeFileFilter([]string{"text/*"})
	if text.Matches(sniffedURI{storage.NewFileURI("/x/blob"), "application"}) {
		t.Fatal("a binary file without an extension is not text")
	}
}
