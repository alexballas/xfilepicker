package dialog

import (
	"bufio"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/alexballas/refyne/v2"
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

// readGTKBookmarks reads the user's GTK bookmarks, from both the current
// and the legacy file. They are only ever read: the sidebar shows them, but
// never changes them.
func readGTKBookmarks(home string) []bookmark {
	var out []bookmark
	for _, name := range []string{
		filepath.Join(configHome(home), "gtk-3.0", "bookmarks"),
		filepath.Join(home, ".gtk-bookmarks"),
	} {
		fh, err := os.Open(name)
		if err != nil {
			continue
		}
		out = append(out, parseGTKBookmarks(fh)...)
		_ = fh.Close()
	}
	return out
}

// parseGTKBookmarks parses lines of the form "file:///path/to/dir Label".
// The label is optional (the folder's name is used then), paths are
// percent-decoded, and anything that is not a local folder (smb://, sftp://
// and so on) is skipped.
func parseGTKBookmarks(r io.Reader) []bookmark {
	var out []bookmark
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		raw, label, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" || u.Path == "" {
			continue
		}
		p := filepath.Clean(filepath.FromSlash(u.Path))
		if label = strings.TrimSpace(label); label == "" {
			label = filepath.Base(p)
		}
		out = append(out, bookmark{path: p, label: label})
	}
	return out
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
