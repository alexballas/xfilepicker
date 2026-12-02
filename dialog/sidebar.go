package dialog

import (
	"os"
	"runtime"
	"strings"

	fyne "github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
)

// sidebarRowKind is what a sidebar row is. The kinds of navigable rows are
// also the sections, in the order they are shown.
type sidebarRowKind int

const (
	rowHeader sidebarRowKind = iota
	rowPlace
	rowBookmark
	rowDevice
)

// sidebarRow is one row of the sidebar: a section header or a location.
type sidebarRow struct {
	kind  sidebarRowKind
	title string // shown as is (already translated)
	icon  fyne.Resource
	uri   fyne.URI // nil for headers
	// available is false while a location does not answer (a hung network
	// mount) or cannot be read. The row is muted but can still be tried.
	available bool
}

func (r sidebarRow) navigable() bool { return r.kind != rowHeader && r.uri != nil }

// sidebarSections are the sidebar's sections in order, with their headers.
var sidebarSections = []struct {
	kind  sidebarRowKind
	title string
}{
	{rowPlace, "Places"},
	{rowBookmark, "Bookmarks"},
	{rowDevice, "Devices"},
}

// buildSidebarRows groups rows by section, keeping their order within each,
// and puts a header before every section that has rows.
func buildSidebarRows(rows []sidebarRow) []sidebarRow {
	out := make([]sidebarRow, 0, len(rows)+len(sidebarSections))
	for _, sec := range sidebarSections {
		started := false
		for _, r := range rows {
			if r.kind != sec.kind {
				continue
			}
			if !started {
				out = append(out, sidebarRow{kind: rowHeader, title: lang.L(sec.title)})
				started = true
			}
			out = append(out, r)
		}
	}
	return out
}

// activeRowFor is the row that contains u: the location itself, or else its
// deepest ancestor among the rows (Pictures inside Pictures/2024, Home
// elsewhere under home, Computer anywhere else). It is -1 when no row
// contains u. Paths compare case-insensitively on Windows.
func activeRowFor(rows []sidebarRow, u fyne.URI, goos string) int {
	if u == nil {
		return -1
	}
	p := foldPath(u.Path(), goos)
	best, bestLen := -1, -1
	for i, r := range rows {
		if !r.navigable() || r.uri.Scheme() != u.Scheme() || r.uri.Authority() != u.Authority() {
			continue
		}
		root := foldPath(r.uri.Path(), goos)
		if n := len(strings.TrimSuffix(root, "/")); n > bestLen && pathWithin(p, root) {
			best, bestLen = i, n
		}
	}
	return best
}

// foldPath lowercases p on Windows, where paths compare case-insensitively.
func foldPath(p, goos string) string {
	if goos == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// pathWithin reports whether the slash-separated path p is root or inside
// it. Trailing slashes are ignored, so "/" and "C:/" contain their volumes.
func pathWithin(p, root string) bool {
	root = strings.TrimSuffix(root, "/")
	p = strings.TrimSuffix(p, "/")
	return p == root || strings.HasPrefix(p, root+"/")
}

// sidebar is the navigation pane: Places, Bookmarks and Devices. It is built
// from paths alone, so it shows at once; the locations that need the disk
// are probed in the background (see refresh) and appear moments later.
type sidebar struct {
	dialog *fileDialog
	list   *sidebarList

	current  fyne.URI // folder shown by the dialog, for the active row
	probeGen int      // only the latest refresh may apply its rows
}

// sidebarMemo is the last complete set of rows, keyed by home folder. A
// dialog opened again starts from it, so the sidebar does not grow row by
// row on every open; the background refresh then brings it up to date.
var sidebarMemo struct {
	home string
	rows []sidebarRow
}

func newSidebar(f *fileDialog) *sidebar {
	s := &sidebar{dialog: f}
	s.list = newSidebarList(f, f.tips, s.activate, f.ensureFocus)

	home, _ := os.UserHomeDir()
	rows := sidebarMemo.rows
	if sidebarMemo.home != home || rows == nil {
		rows = buildSidebarRows(baseSidebarRows(home))
	}
	s.setRows(rows)
	return s
}

// baseSidebarRows are the rows known without touching the disk.
func baseSidebarRows(home string) []sidebarRow {
	var rows []sidebarRow
	if home != "" {
		rows = append(rows, homeRow(home))
	}
	return append(rows, computerRows()...)
}

func homeRow(home string) sidebarRow {
	return sidebarRow{kind: rowPlace, title: lang.L("Home"), icon: theme.HomeIcon(), uri: storage.NewFileURI(home), available: true}
}

// setRows replaces the rows, keeping the active row on the current folder.
func (s *sidebar) setRows(rows []sidebarRow) {
	s.list.setRows(rows)
	s.list.setActive(activeRowFor(rows, s.current, runtime.GOOS))
}

// refresh looks up the locations that need the disk (standard folders,
// bookmarks, volumes, drives) off the UI thread and shows them when ready.
// A location that does not answer in time is shown muted rather than
// holding the rest back.
func (s *sidebar) refresh() {
	s.probeGen++
	gen := s.probeGen
	home, _ := os.UserHomeDir()
	apply := func(rows []sidebarRow, final bool) {
		if gen != s.probeGen {
			return
		}
		s.setRows(rows)
		if final {
			sidebarMemo.home, sidebarMemo.rows = home, rows
		}
	}
	startSidebarProbe(func() {
		resolveSidebarRows(sidebarCandidates(home), func(rows []sidebarRow, final bool) {
			fyne.Do(func() { apply(rows, final) })
		})
	})
}

// SyncSelection marks the row that contains uri, the folder now shown.
func (s *sidebar) SyncSelection(uri fyne.URI) {
	s.current = uri
	s.list.setActive(activeRowFor(s.list.rows, uri, runtime.GOOS))
}

// activate opens row id, picked with the pointer or (keyboard) with Return
// or Space. The row is marked at once, so the pick shows before the folder
// has been read, and it is taken as the current folder so rows arriving
// meanwhile keep the mark on it; if it cannot be opened, the dialog puts the
// mark back (see failLoad). Activating the row already marked opens it
// again, which is a quick way back to Home with the search cleared.
func (s *sidebar) activate(id int, keyboard bool) {
	if !s.list.isNavigable(id) {
		return
	}
	u := s.list.rows[id].uri
	s.current = u
	s.list.setActive(id)
	f := s.dialog
	f.navigateTo(u, loadRequest{})
	// Hand the keyboard to the folder just opened, so arrows, Return and
	// type-to-search act on its contents straight away. Its focus ring shows
	// only if the keyboard made the pick.
	if f.fileList != nil {
		f.fileList.focusActiveView(f.focusCanvas())
		f.fileList.setFocusVisible(keyboard)
	}
}

// placesMenu lists the sidebar as a menu, for when it is hidden.
func (s *sidebar) placesMenu() *fyne.Menu {
	var items []*fyne.MenuItem
	for _, r := range s.list.rows {
		if r.kind == rowHeader {
			if len(items) > 0 {
				items = append(items, fyne.NewMenuItemSeparator())
			}
			continue
		}
		u := r.uri
		item := fyne.NewMenuItem(r.title, func() { s.dialog.navigateTo(u, loadRequest{}) })
		item.Icon = r.icon
		items = append(items, item)
	}
	return fyne.NewMenu("", items...)
}
