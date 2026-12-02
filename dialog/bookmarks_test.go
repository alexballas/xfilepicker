package dialog

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/alexballas/refyne/v2/storage"
)

func TestBookmarkCandidates_SkipWhatTheSidebarShows(t *testing.T) {
	taken := map[string]bool{placeKey(storage.NewFileURI("/home/me/Documents")): true}
	cands := bookmarkCandidates([]bookmark{
		{"/home/me/Documents", "Documents"}, // already a place
		{"/home/me/test", "test"},
		{"/home/me/test", "test again"}, // in both bookmark files
		{"/srv", "Server"},
	}, taken)
	var titles []string
	for _, c := range cands {
		titles = append(titles, c.row.title)
		if c.row.kind != rowBookmark || !c.optional || c.probe == nil {
			t.Errorf("%s: a bookmark row, checked and dropped when its folder is gone", c.row.title)
		}
	}
	if got := strings.Join(titles, "|"); got != "test|Server" {
		t.Fatalf("got %s", got)
	}
}

// The sidebar shows the user's real GTK bookmarks, deepest first.
func TestSidebar_ShowsGTKBookmarks(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("GTK bookmarks are the Linux and BSD source; see nativeBookmarks")
	}
	home := makeTree(t, "Documents/", "code/xfp/", "Music/")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := os.MkdirAll(filepath.Join(home, ".config", "gtk-3.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		"file://" + filepath.ToSlash(filepath.Join(home, "code")) + " Code",
		"file://" + filepath.ToSlash(filepath.Join(home, "Documents")), // a place already
		"file://" + filepath.ToSlash(filepath.Join(home, "gone")) + " Gone",
		"smb://nas/share NAS",
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "gtk-3.0", "bookmarks"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}

	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	var bookmarks []string
	for _, r := range d.sidebar.list.rows {
		if r.kind == rowBookmark {
			bookmarks = append(bookmarks, r.title)
		}
	}
	if got := strings.Join(bookmarks, "|"); got != "Code" {
		t.Fatalf("only the existing local bookmark that is not a place shows, got %q", got)
	}

	d.navigateTo(storage.NewFileURI(filepath.Join(home, "code", "xfp")), loadRequest{})
	if activeTitle(d) != "Code" {
		t.Fatalf("inside a bookmarked folder, the bookmark is active, got %q", activeTitle(d))
	}
}
