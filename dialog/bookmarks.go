package dialog

import (
	"path/filepath"
	"runtime"
	"strings"

	fyne "github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
)

// bookmark is a folder the user pinned in their file manager: a GTK
// bookmark (Nautilus and the GTK file chooser), a Finder sidebar favorite, or
// a folder pinned to Windows' Quick Access. nativeBookmarks reads them for
// the platform; they are only ever read, never changed.
type bookmark struct {
	path, label string
}

// bookmarkCandidates turns bookmarks into sidebar rows, skipping folders
// already in the sidebar (taken, by placeKey) and repeated bookmarks.
// Bookmarks of folders that no longer exist are dropped.
func bookmarkCandidates(bookmarks []bookmark, taken map[string]bool) []placeCandidate {
	var out []placeCandidate
	for _, b := range bookmarks {
		uri := storage.NewFileURI(b.path)
		key := placeKey(uri)
		if taken[key] {
			continue
		}
		taken[key] = true
		title := b.label
		if title == "" {
			title = filepath.Base(b.path)
		}
		out = append(out, placeCandidate{
			row:      sidebarRow{kind: rowBookmark, title: title, icon: theme.FolderIcon(), uri: uri},
			optional: true,
			probe:    probeFolderIcon,
		})
	}
	return out
}

// placeKey identifies a sidebar location for de-duplication: its URI,
// server included (\\nas1\media and \\nas2\media share a path), and
// ignoring case on Windows as activeRowFor does.
func placeKey(u fyne.URI) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(u.String())
	}
	return u.String()
}

// parseRecords splits the "path\x1fname\x1e" records the native bookmark
// readers return (macOS, Windows). An empty name is filled in from the path
// by bookmarkCandidates.
func parseRecords(s string) []bookmark {
	var out []bookmark
	for _, rec := range strings.Split(s, "\x1e") {
		p, name, ok := strings.Cut(rec, "\x1f")
		if !ok || p == "" {
			continue
		}
		out = append(out, bookmark{path: p, label: name})
	}
	return out
}
