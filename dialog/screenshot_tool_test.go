//go:build screenshot

package dialog

// Developer tool: renders the dialog headlessly with the software painter and
// writes PNGs so UI changes can be reviewed visually without a display.
//
//	XFP_SHOT_DIR=/path/to/sample/dir XFP_SHOT_OUT=/tmp/shots \
//	  go test -tags screenshot -run TestScreenshots ./dialog/
//
// XFP_SHOT_DIR defaults to the user's home directory, XFP_SHOT_OUT to ./shots.
// XFP_SHOT_PRIMARY previews a host app's accent: "rrggbb" for both variants or
// "light,dark" (e.g. 9b3bdd,bb7cf2); selection, focus and the text colour on
// the accent are derived from it.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

type shotScenario struct {
	name    string
	size    fyne.Size
	dark    bool
	prepare func(t *testing.T, w fyne.Window) *fileDialog
}

func TestScreenshots(t *testing.T) {
	dir := os.Getenv("XFP_SHOT_DIR")
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	out := os.Getenv("XFP_SHOT_OUT")
	if out == "" {
		out = "shots"
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	lister, err := storage.ListerForURI(storage.NewFileURI(dir))
	if err != nil {
		t.Fatalf("cannot list %s: %v", dir, err)
	}

	openIn := func(dirFor func(*testing.T) fyne.ListableURI, mode openDialogMode, multi bool, view ViewLayout) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			lister := dirFor(t)
			fd := newDialogBase(w)
			fd.mode = mode
			fd.allowMultiple = multi
			fd.callback = closeReaders
			fd.folderCallback = func(fyne.ListableURI, error) {}
			fd.saveCallback = func(fyne.URIWriteCloser, error) {}
			fd.loadPrefs()
			fd.view = view
			fd.dir = lister
			if mode == openDialogModeSave {
				fd.SetFileName("untitled.txt")
			}
			fd.Show()
			fd.SetLocation(lister)
			return fd
		}
	}
	fixture := func(*testing.T) fyne.ListableURI { return lister }
	open := func(mode openDialogMode, multi bool, view ViewLayout) func(*testing.T, fyne.Window) *fileDialog {
		return openIn(fixture, mode, multi, view)
	}

	// tree builds a throwaway folder for state scenarios. Names ending in "/"
	// are folders; "locked/" is made unreadable (chmod 000).
	tree := func(names ...string) func(*testing.T) fyne.ListableURI {
		return func(t *testing.T) fyne.ListableURI {
			root := filepath.Join(t.TempDir(), "Shared Drive")
			for _, name := range append([]string{""}, names...) {
				p := filepath.Join(root, name)
				if name == "" || name[len(name)-1] == '/' {
					if err := os.MkdirAll(p, 0o755); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := os.WriteFile(p, make([]byte, 1024*len(name)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			locked := filepath.Join(root, "locked")
			if _, err := os.Stat(locked); err == nil {
				_ = os.Chmod(locked, 0)
				t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
			}
			l, err := storage.ListerForURI(storage.NewFileURI(root))
			if err != nil {
				t.Fatal(err)
			}
			return l
		}
	}
	// photos builds a folder of generated pictures in assorted shapes for the
	// thumbnail scenarios: landscape, portrait, panorama, square, a tiny
	// icon, a transparent PNG and a JPEG stored sideways with EXIF
	// orientation 6 (its sun must end up top-left once turned upright).
	photos := func(t *testing.T) fyne.ListableURI {
		root := filepath.Join(t.TempDir(), "Photos")
		if err := os.MkdirAll(filepath.Join(root, "Albums"), 0o755); err != nil {
			t.Fatal(err)
		}
		shots := []struct {
			name   string
			w, h   int
			hue    int
			alpha  bool
			rotate bool
		}{
			{"IMG_2041.jpg", 1600, 1200, 0, false, false},
			{"IMG_2042.jpg", 900, 1200, 1, false, false},
			{"panorama.jpg", 2400, 600, 2, false, false},
			{"square.png", 800, 800, 3, false, false},
			{"tiny.png", 24, 24, 1, false, false},
			{"logo.png", 400, 300, 2, true, false},
			{"sideways.jpg", 1200, 900, 0, false, true},
		}
		for _, p := range shots {
			writeShotPhoto(t, filepath.Join(root, p.name), p.w, p.h, p.hue, p.alpha, p.rotate)
		}
		_ = os.WriteFile(filepath.Join(root, "captions.txt"), []byte("Summer 2026"), 0o644)
		l, err := storage.ListerForURI(storage.NewFileURI(root))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	zoomed := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.setZoomLevel(len(zoomLevels) - 1)
			t.Cleanup(func() { fd.setZoomLevel(defaultZoomLevelIndex) })
			return fd
		}
	}

	child := func(parent func(*testing.T) fyne.ListableURI, name string) func(*testing.T) fyne.ListableURI {
		return func(t *testing.T) fyne.ListableURI {
			p := parent(t)
			return &plainLister{storage.NewFileURI(filepath.Join(p.Path(), name))}
		}
	}

	// enter double-clicks the named entry, as the user would.
	enter := func(base func(*testing.T, fyne.Window) *fileDialog, name string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			for _, u := range fd.fileList.filtered {
				if u.Name() == name {
					fd.navigateToEntry(fd.fileList.entry(u))
					return fd
				}
			}
			t.Fatalf("%s not listed", name)
			return fd
		}
	}

	withFilter := func(base func(*testing.T, fyne.Window) *fileDialog, exts ...string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.SetFilter(storage.NewExtensionFileFilter(exts))
			return fd
		}
	}

	sorted := func(base func(*testing.T, fyne.Window) *fileDialog, field sortField, asc bool) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.setSortOrder(field, asc)
			t.Cleanup(func() { fd.setSortOrder(sortByName, true) })
			return fd
		}
	}

	loading := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.loading = true
			fd.updateContentState()
			return fd
		}
	}

	selectSome := func(base func(*testing.T, fyne.Window) *fileDialog, ids ...int) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			if len(ids) == 1 {
				fd.Select(ids[0])
				fd.focusFileList(ids[0])
			} else {
				fd.SelectMultiple(ids)
				fd.focusFileList(ids[len(ids)-1])
			}
			return fd
		}
	}

	search := func(base func(*testing.T, fyne.Window) *fileDialog, q string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			for _, r := range q {
				fd.appendRuneToSearch(r)
			}
			return fd
		}
	}

	// openOptions taps the toolbar's ⋮ button, exercising the real menu
	// path rather than calling ShowMenu directly.
	openOptions := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			test.Tap(fd.header.more)
			return fd
		}
	}

	// contextMenu opens the item context menu on the n-th rendered file cell.
	contextMenu := func(base func(*testing.T, fyne.Window) *fileDialog, n int) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			seen := 0
			item := findObject(fd.content, func(o fyne.CanvasObject) bool {
				fi, ok := o.(*fileItem)
				if !ok || fi.uri == nil || !fi.Visible() {
					return false
				}
				seen++
				return seen > n
			})
			if item == nil {
				t.Fatal("file item not found")
			}
			item.(*fileItem).showContextMenu(fyne.NewPos(24, 24))
			return fd
		}
	}

	// keyboardSelect selects item from with a click, then extends with
	// Shift+arrows to through and moves the cursor alone (Ctrl) to cursor, so
	// the focus ring shows apart from (or inside) the selection.
	keyboardSelect := func(base func(*testing.T, fyne.Window) *fileDialog, from, through, cursor int) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fl := fd.fileList
			fd.Select(from)
			fd.focusFileList(from)
			for id := from + 1; id <= through; id++ {
				fl.setKeyboardHighlight(id)
				fl.navigateFromKeyboard(id, fyne.KeyModifierShift)
			}
			if cursor != through {
				fl.setKeyboardHighlight(cursor)
				fl.navigateFromKeyboard(cursor, fyne.KeyModifierControl)
			}
			return fd
		}
	}

	withHidden := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.setShowHidden(true)
			t.Cleanup(func() { fd.setShowHidden(false) })
			return fd
		}
	}

	// home builds a stand-in home folder (HOME points at it, so the special
	// folders get their emblems) and opens it.
	home := func(t *testing.T) fyne.ListableURI {
		root := filepath.Join(t.TempDir(), "alex")
		for _, d := range []string{"Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos", "Projects"} {
			if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		_ = os.WriteFile(filepath.Join(root, "todo.txt"), []byte("milk"), 0o644)
		t.Setenv("HOME", root)
		l, err := storage.ListerForURI(storage.NewFileURI(root))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	// hoverHeader points at the list header's Modified title.
	hoverHeader := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.listHeader.cells[1].MouseIn(nil)
			return fd
		}
	}

	// header helpers drive the toolbar the way the user would.
	locationEntry := func(base func(*testing.T, fyne.Window) *fileDialog, typed string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.showLocationEntry("")
			if typed != "" {
				fd.header.location.SetText(typed)
				fd.submitLocation(typed)
			}
			return fd
		}
	}
	goUp := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.goUp()
			return fd
		}
	}
	hoverTip := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			fd.header.up.MouseIn(&desktop.MouseEvent{})
			fd.tips.show()
			return fd
		}
	}
	tapHeader := func(base func(*testing.T, fyne.Window) *fileDialog, pick func(*header) fyne.Tappable) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			test.Tap(pick(fd.header))
			return fd
		}
	}
	openMore := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			r := test.WidgetRenderer(fd.header.path).(*breadcrumbRenderer)
			test.Tap(r.more)
			return fd
		}
	}
	savedAs := func(name string, view ViewLayout) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := newDialogBase(w)
			fd.mode = openDialogModeSave
			fd.saveCallback = func(fyne.URIWriteCloser, error) {}
			fd.loadPrefs()
			fd.view = view
			fd.dir = lister
			fd.SetFileName(name)
			fd.Show()
			return fd
		}
	}
	hoverDivider := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fd.split.handle.MouseIn(&desktop.MouseEvent{})
			return fd
		}
	}

	// rightClick right-clicks the rendered cell showing name.
	rightClick := func(base func(*testing.T, fyne.Window) *fileDialog, name string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			item := findObject(fd.content, func(o fyne.CanvasObject) bool {
				fi, ok := o.(*fileItem)
				return ok && fi.uri != nil && fi.Visible() && fi.uri.Name() == name && fi.currentView == fd.view
			})
			if item == nil {
				t.Fatalf("%s not rendered", name)
			}
			item.(*fileItem).TappedSecondary(&fyne.PointEvent{Position: fyne.NewPos(40, 28)})
			return fd
		}
	}
	// rightClickBackground right-clicks the empty space below the items and
	// opens the submenu labelled sub, if any.
	rightClickBackground := func(base func(*testing.T, fyne.Window) *fileDialog, sub string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			view := fd.fileList.activeView()
			view.(fyne.SecondaryTappable).TappedSecondary(&fyne.PointEvent{Position: fyne.NewPos(view.Size().Width*0.45, view.Size().Height-150)})
			if sub != "" {
				for _, item := range fd.backgroundMenu().Items {
					if item.IsSeparator {
						continue
					}
					fd.activeMenu.ActivateNext()
					if item.Label == sub {
						fd.activeMenu.ActivateLastSubmenu()
						break
					}
				}
			}
			return fd
		}
	}
	// keyboardMenu presses Shift+F10 in the file view.
	keyboardMenu := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			fd.fileList.contextMenuFromKeyboard()
			return fd
		}
	}
	// copySelection presses Ctrl+C in the file view.
	copySelection := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			fd.fileList.typedShortcut(&fyne.ShortcutCopy{})
			return fd
		}
	}
	hoverView := func(base func(*testing.T, fyne.Window) *fileDialog, i int) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			seg := fd.header.view.segments[i]
			seg.MouseIn(&desktop.MouseEvent{})
			fd.tips.show()
			return fd
		}
	}

	// sidebarHome builds a stand-in home with XDG folders (Pictures
	// localised as "Bilder") and GTK bookmarks, and opens a folder inside the
	// deepest bookmark, so the sidebar's sections and active row show.
	sidebarHome := func(t *testing.T) fyne.ListableURI {
		root := filepath.Join(t.TempDir(), "alex")
		for _, d := range []string{"Desktop", "Documents", "Downloads", "Music", "Bilder", "Videos", "Projects/xfilepicker/dialog", "Projects/website", "Archive/2019 Taxes"} {
			if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range []string{"sidebar.go", "sidebar_view.go", "bookmarks.go", "README.md"} {
			_ = os.WriteFile(filepath.Join(root, "Projects/xfilepicker/dialog", f), []byte("package dialog"), 0o644)
		}
		config := filepath.Join(root, ".config")
		_ = os.MkdirAll(filepath.Join(config, "gtk-3.0"), 0o755)
		_ = os.WriteFile(filepath.Join(config, "user-dirs.dirs"), []byte("XDG_PICTURES_DIR=\"$HOME/Bilder\"\nXDG_DOWNLOAD_DIR=\"$HOME/Downloads\"\n"), 0o644)
		bookmarks := []string{
			"file://" + filepath.ToSlash(filepath.Join(root, "Projects")),
			"file://" + filepath.ToSlash(filepath.Join(root, "Projects/xfilepicker")) + " xfilepicker",
			"file://" + filepath.ToSlash(filepath.Join(root, "Archive/2019%20Taxes")) + " Taxes, the long-term archive of 2019",
			"file://" + filepath.ToSlash(filepath.Join(root, "Documents")) + " Documents",
			"smb://nas/share Shared",
		}
		_ = os.WriteFile(filepath.Join(config, "gtk-3.0", "bookmarks"), []byte(strings.Join(bookmarks, "\n")), 0o644)
		t.Setenv("HOME", root)
		t.Setenv("XDG_CONFIG_HOME", config)
		l, err := storage.ListerForURI(storage.NewFileURI(filepath.Join(root, "Projects/xfilepicker/dialog")))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	sidebarRowNamed := func(t *testing.T, fd *fileDialog, title string) *sidebarItem {
		for i, r := range fd.sidebar.list.rows {
			if r.kind != rowHeader && r.title == title {
				return fd.sidebar.list.items[i].(*sidebarItem)
			}
		}
		t.Fatalf("no sidebar row %q", title)
		return nil
	}
	// hoverSidebar points at the sidebar row titled title, with its tooltip.
	hoverSidebar := func(base func(*testing.T, fyne.Window) *fileDialog, title string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			sidebarRowNamed(t, fd, title).MouseIn(&desktop.MouseEvent{})
			fd.tips.show()
			return fd
		}
	}
	// keyboardSidebar tabs into the sidebar and moves its cursor down.
	keyboardSidebar := func(base func(*testing.T, fyne.Window) *fileDialog, downs int) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			l := fd.sidebar.list
			fd.focusCanvas().Focus(l)
			for range downs {
				l.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
			}
			return fd
		}
	}
	// hungVolume adds a network volume that never answers.
	hungVolume := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			orig, first, timeout := sidebarCandidates, sidebarFirstReport, sidebarProbeTimeout
			hung := make(chan struct{})
			sidebarCandidates = func(home string) []placeCandidate {
				return append(orig(home), placeCandidate{
					row:   sidebarRow{kind: rowDevice, title: "Media Server", icon: theme.StorageIcon(), uri: storage.NewFileURI("/mnt/media-server")},
					probe: func(*sidebarRow) error { <-hung; return nil },
				})
			}
			sidebarFirstReport, sidebarProbeTimeout = 10*time.Millisecond, 40*time.Millisecond
			t.Cleanup(func() {
				sidebarCandidates, sidebarFirstReport, sidebarProbeTimeout = orig, first, timeout
				close(hung)
			})
			return base(t, w)
		}
	}

	// typeName types text into a save dialog's name field.
	typeName := func(base func(*testing.T, fyne.Window) *fileDialog, text string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			// Replace the whole name as typing over a selection does.
			fd.saveName.TypedShortcut(&fyne.ShortcutSelectAll{})
			test.Type(fd.saveName, text)
			return fd
		}
	}
	// clickNamed selects the named items the way clicks do, keyboard in the
	// listing.
	clickNamed := func(base func(*testing.T, fyne.Window) *fileDialog, names ...string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			var ids []int
			for _, n := range names {
				for i, u := range fd.fileList.filtered {
					if u.Name() == n {
						ids = append(ids, i)
					}
				}
			}
			if len(ids) == 1 {
				fd.Select(ids[0])
			} else {
				fd.SelectMultiple(ids)
			}
			fd.focusFileList(ids[len(ids)-1])
			fd.fileList.setFocusVisible(false)
			return fd
		}
	}
	tapChip := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			test.Tap(fd.filterChip)
			return fd
		}
	}
	newFolder := func(base func(*testing.T, fyne.Window) *fileDialog, typed string) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			fd.showNewFolderDialog()
			if typed != "" {
				e := w.Canvas().Focused().(*dialogEntry)
				e.SetText(typed)
			}
			return fd
		}
	}
	saveOver := func(base func(*testing.T, fyne.Window) *fileDialog) func(*testing.T, fyne.Window) *fileDialog {
		return func(t *testing.T, w fyne.Window) *fileDialog {
			fd := base(t, w)
			fyne.DoAndWait(func() {})
			fd.confirm()
			return fd
		}
	}

	large := fyne.NewSize(1100, 720)
	scenarios := []shotScenario{
		{name: "01_open_multi_grid_light", size: large, prepare: open(openDialogModeFile, true, GridView)},
		{name: "02_open_multi_grid_dark", size: large, dark: true, prepare: open(openDialogModeFile, true, GridView)},
		{name: "03_open_multi_list_light", size: large, prepare: open(openDialogModeFile, true, ListView)},
		{name: "04_open_multi_list_dark_selected", size: large, dark: true, prepare: selectSome(open(openDialogModeFile, true, ListView), 3, 4, 5)},
		{name: "05_grid_selected_light", size: large, prepare: selectSome(open(openDialogModeFile, true, GridView), 6)},
		{name: "06_save_mode", size: large, prepare: open(openDialogModeSave, false, ListView)},
		{name: "07_folder_mode", size: large, prepare: open(openDialogModeFolder, false, GridView)},
		{name: "08_search_active", size: large, prepare: search(open(openDialogModeFile, true, GridView), "png")},
		{name: "09_search_no_results", size: large, prepare: search(open(openDialogModeFile, true, GridView), "zzzzqqq")},
		{name: "10_narrow_window", size: fyne.NewSize(640, 520), prepare: open(openDialogModeFile, true, GridView)},
		{name: "11_single_open_list", size: large, prepare: selectSome(open(openDialogModeFile, false, ListView), 7)},
		{name: "12_options_menu_light", size: large, prepare: openOptions(open(openDialogModeFile, true, GridView))},
		{name: "13_context_menu_dark", size: large, dark: true, prepare: contextMenu(selectSome(open(openDialogModeFile, true, ListView), 4), 4)},
		{name: "14_empty_folder_light", size: large, prepare: openIn(tree(), openDialogModeFile, true, GridView)},
		{name: "15_empty_folder_save_dark", size: large, dark: true, prepare: openIn(tree(), openDialogModeSave, false, ListView)},
		{name: "16_permission_banner_light", size: large, prepare: enter(openIn(tree("locked/", "Reports/", "q3.pdf", "notes.txt"), openDialogModeFile, true, GridView), "locked")},
		{name: "17_permission_banner_dark", size: large, dark: true, prepare: enter(openIn(tree("locked/", "Reports/", "q3.pdf", "notes.txt"), openDialogModeFile, true, ListView), "locked")},
		{name: "18_error_state_light", size: large, prepare: openIn(child(tree("locked/"), "locked"), openDialogModeFile, true, GridView)},
		{name: "19_only_hidden_dark", size: large, dark: true, prepare: openIn(tree(".config", ".cache/"), openDialogModeFile, true, GridView)},
		{name: "20_filtered_out_light", size: large, prepare: withFilter(openIn(tree("a.txt", "b.md", "c.go"), openDialogModeFile, true, GridView), ".png", ".jpg")},
		{name: "21_folder_mode_no_folders", size: large, prepare: openIn(tree("a.txt", "b.md"), openDialogModeFolder, false, GridView)},
		{name: "22_loading_dark", size: large, dark: true, prepare: loading(open(openDialogModeFile, true, GridView))},
		{name: "23_sort_size_list", size: large, prepare: sorted(open(openDialogModeFile, true, ListView), sortBySize, false)},
		{name: "25_thumbnails_light", size: large, prepare: openIn(photos, openDialogModeFile, true, GridView)},
		{name: "26_thumbnails_dark_selected", size: large, dark: true, prepare: selectSome(openIn(photos, openDialogModeFile, true, GridView), 2, 3)},
		{name: "27_thumbnails_zoom2_light", size: large, prepare: zoomed(openIn(photos, openDialogModeFile, true, GridView))},
		{name: "28_list_keyboard_focus_dark", size: large, dark: true, prepare: keyboardSelect(open(openDialogModeFile, true, ListView), 3, 5, 8)},
		{name: "29_grid_keyboard_focus_light", size: large, prepare: keyboardSelect(open(openDialogModeFile, true, GridView), 6, 7, 7)},
		{name: "30_hidden_shown_list_light", size: large, prepare: withHidden(open(openDialogModeFile, true, ListView))},
		{name: "31_hidden_shown_grid_dark", size: large, dark: true, prepare: withHidden(open(openDialogModeFile, true, GridView))},
		{name: "32_special_folders_grid_light", size: large, prepare: openIn(home, openDialogModeFile, false, GridView)},
		{name: "33_special_folders_list_dark", size: large, dark: true, prepare: openIn(home, openDialogModeFile, false, ListView)},
		{name: "34_list_narrow_light", size: fyne.NewSize(760, 520), prepare: selectSome(open(openDialogModeFile, true, ListView), 4, 5, 9)},
		{name: "35_list_header_hover_light", size: large, prepare: hoverHeader(sorted(open(openDialogModeFile, true, ListView), sortByDate, false))},
		{name: "36_location_entry_light", size: large, prepare: locationEntry(open(openDialogModeFile, true, GridView), "")},
		{name: "37_location_error_dark", size: large, dark: true, prepare: locationEntry(open(openDialogModeFile, true, ListView), "~/no/such/folder")},
		{name: "38_up_reveals_child_light", size: large, prepare: goUp(open(openDialogModeFile, true, ListView))},
		{name: "39_tooltip_light", size: large, prepare: hoverTip(goUp(open(openDialogModeFile, true, GridView)))},
		{name: "40_tiny_places_menu_light", size: fyne.NewSize(520, 480), prepare: tapHeader(open(openDialogModeFile, true, ListView), func(h *header) fyne.Tappable { return h.places })},
		{name: "41_sort_menu_dark", size: large, dark: true, prepare: tapHeader(open(openDialogModeFile, true, ListView), func(h *header) fyne.Tappable { return h.sort })},
		{name: "42_compact_search_open_light", size: fyne.NewSize(700, 520), prepare: search(open(openDialogModeFile, true, GridView), "png")},
		{name: "43_save_existing_name_dark", size: large, dark: true, prepare: savedAs("notes.txt", ListView)},
		{name: "44_divider_hover_light", size: large, prepare: hoverDivider(open(openDialogModeFile, true, GridView))},
		{name: "45_path_overflow_menu_light", size: fyne.NewSize(640, 520), prepare: openMore(open(openDialogModeFile, true, GridView))},
		{name: "46_folder_mode_narrow_dark", size: fyne.NewSize(640, 520), dark: true, prepare: open(openDialogModeFolder, false, GridView)},
		{name: "47_tooltip_tiny_dark", size: fyne.NewSize(520, 480), dark: true, prepare: hoverTip(open(openDialogModeSave, false, ListView))},
		{name: "48_tiny_more_menu_dark", size: fyne.NewSize(520, 480), dark: true, prepare: openOptions(open(openDialogModeFile, true, GridView))},
		{name: "49_context_menu_single_light", size: large, prepare: rightClick(open(openDialogModeFile, false, ListView), "notes.txt")},
		{name: "50_background_menu_sort_dark", size: large, dark: true, prepare: rightClickBackground(open(openDialogModeFile, true, GridView), "Sort By")},
		{name: "51_folder_mode_menu_dark", size: large, dark: true, prepare: rightClick(open(openDialogModeFolder, false, GridView), "Projects")},
		{name: "52_save_mode_menu_light", size: large, prepare: rightClick(open(openDialogModeSave, false, ListView), "notes.txt")},
		{name: "53_multi_menu_group_light", size: large, prepare: rightClick(selectSome(open(openDialogModeFile, true, GridView), 4, 5, 6), "budget 2026.xlsx")},
		{name: "54_copy_toast_dark", size: large, dark: true, prepare: copySelection(selectSome(open(openDialogModeFile, true, ListView), 4, 5, 6))},
		{name: "55_keyboard_menu_grid_light", size: large, prepare: keyboardMenu(keyboardSelect(open(openDialogModeFile, true, GridView), 7, 7, 7))},
		{name: "56_background_menu_folder_mode_light", size: fyne.NewSize(640, 520), prepare: rightClickBackground(open(openDialogModeFolder, false, ListView), "")},
		{name: "57_view_tooltip_hint_dark", size: large, dark: true, prepare: hoverView(open(openDialogModeFile, true, GridView), 1)},
		{name: "58_sidebar_bookmarks_light", size: large, prepare: hoverSidebar(openIn(sidebarHome, openDialogModeFile, true, GridView), "Bilder")},
		{name: "59_sidebar_keyboard_dark", size: large, dark: true, prepare: keyboardSidebar(openIn(sidebarHome, openDialogModeFile, false, ListView), 3)},
		{name: "60_sidebar_unavailable_dark", size: large, dark: true, prepare: hoverSidebar(hungVolume(openIn(sidebarHome, openDialogModeFolder, false, GridView)), "Media Server")},
		{name: "61_sidebar_truncated_save_light", size: fyne.NewSize(760, 560), prepare: hoverSidebar(openIn(sidebarHome, openDialogModeSave, false, ListView), "Taxes, the long-term archive of 2019")},
		{name: "62_save_validation_error_light", size: large, prepare: typeName(open(openDialogModeSave, false, ListView), "missing/report.txt")},
		{name: "63_save_folder_picked_dark", size: large, dark: true, prepare: clickNamed(open(openDialogModeSave, false, ListView), "Projects")},
		{name: "64_filter_chip_light", size: large, prepare: withFilter(open(openDialogModeFile, true, GridView), ".png", ".jpg", ".jpeg", ".gif")},
		{name: "65_filter_menu_dark", size: large, dark: true, prepare: tapChip(withFilter(open(openDialogModeFile, true, ListView), ".png", ".jpg"))},
		{name: "66_new_folder_taken_light", size: large, prepare: newFolder(open(openDialogModeSave, false, ListView), "Projects")},
		{name: "67_new_folder_dark", size: large, dark: true, prepare: newFolder(open(openDialogModeFile, true, GridView), "")},
		{name: "68_replace_confirm_light", size: large, prepare: saveOver(savedAs("notes.txt", ListView))},
		{name: "69_mixed_selection_footer_light", size: large, prepare: clickNamed(open(openDialogModeFile, true, ListView), "Music", "archive.zip", "main.go")},
		{name: "70_save_narrow_error_dark", size: fyne.NewSize(640, 520), dark: true, prepare: typeName(open(openDialogModeSave, false, ListView), "Projects")},
		{name: "71_folder_selected_dark", size: large, dark: true, prepare: clickNamed(open(openDialogModeFolder, false, ListView), "Projects")},
		{name: "72_single_file_grid_dark", size: large, dark: true, prepare: clickNamed(open(openDialogModeFile, false, GridView), "a_very_long_file_name_that_should_get_truncated_nicely_in_grid.tar.gz")},
		{name: "73_filter_narrow_light", size: fyne.NewSize(640, 520), prepare: clickNamed(withFilter(open(openDialogModeFile, true, ListView), ".png", ".jpg"), "portrait.png", "sunset_beach.png")},
		{name: "24_no_results_dark_narrow", size: fyne.NewSize(640, 520), dark: true, prepare: search(open(openDialogModeFile, true, ListView), "a-very-long-query-that-does-not-match")},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			a := test.NewTempApp(t)
			base := theme.LightTheme() //nolint:staticcheck
			if sc.dark {
				base = theme.DarkTheme() //nolint:staticcheck
			}
			a.Settings().SetTheme(withShotAccent(t, base, sc.dark))
			w := test.NewWindow(container.NewStack(widget.NewLabel("parent window")))
			defer w.Close()
			w.Resize(sc.size)

			fd := sc.prepare(t, w)
			// Let debounced thumbnail loads and deferred layout callbacks settle.
			for i := 0; i < 10; i++ {
				time.Sleep(80 * time.Millisecond)
				fyne.DoAndWait(func() {})
			}
			_ = fd

			img := w.Canvas().Capture()
			path := filepath.Join(out, sc.name+".png")
			fh, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(fh, img); err != nil {
				t.Fatal(err)
			}
			_ = fh.Close()
			t.Logf("wrote %s", path)
		})
	}
}

// plainLister is a lister that skips storage.ListerForURI's readability check,
// so a scenario can start in a folder that cannot be read.
type plainLister struct{ fyne.URI }

func (l *plainLister) List() ([]fyne.URI, error) { return storage.List(l.URI) }

// writeShotPhoto writes a w x h stand-in photo: a sky gradient over darker
// ground with a sun in the top-left corner. alpha cuts it to a rounded badge
// on a transparent background (PNG only). rotate stores it turned 90°
// counter-clockwise with EXIF orientation 6, as a phone held sideways does.
func writeShotPhoto(t *testing.T, path string, w, h, hue int, alpha, rotate bool) {
	t.Helper()
	palettes := [][3]color.NRGBA{
		{{255, 170, 110, 255}, {120, 160, 230, 255}, {60, 90, 60, 255}},   // sunset
		{{150, 200, 255, 255}, {40, 110, 200, 255}, {200, 180, 120, 255}}, // beach
		{{250, 230, 160, 255}, {90, 150, 120, 255}, {40, 70, 50, 255}},    // forest
		{{220, 200, 255, 255}, {120, 90, 200, 255}, {50, 40, 80, 255}},    // dusk
	}
	pal := palettes[hue%len(palettes)]
	mix := func(a, b color.NRGBA, f float64) color.NRGBA {
		l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*f) }
		return color.NRGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	sunX, sunY, sunR := float64(w)*0.25, float64(h)*0.3, float64(min(w, h))*0.12
	for y := range h {
		for x := range w {
			fy := float64(y) / float64(h)
			c := mix(pal[0], pal[1], fy/0.7)
			if fy > 0.7 {
				c = mix(pal[2], pal[1], (1-fy)*0.5)
			}
			dx, dy := float64(x)-sunX, float64(y)-sunY
			if dx*dx+dy*dy < sunR*sunR {
				c = color.NRGBA{255, 245, 200, 255}
			}
			if alpha {
				// A rounded badge: transparent outside an inset ellipse.
				ex := (float64(x) - float64(w)/2) / (float64(w) * 0.45)
				ey := (float64(y) - float64(h)/2) / (float64(h) * 0.45)
				if ex*ex+ey*ey > 1 {
					c = color.NRGBA{}
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}

	var buf bytes.Buffer
	var err error
	switch {
	case strings.HasSuffix(path, ".png"):
		err = png.Encode(&buf, img)
	case rotate:
		// Store it turned counter-clockwise; orientation 6 turns it back.
		side := image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := range h {
			for x := range w {
				side.SetNRGBA(y, w-1-x, img.NRGBAAt(x, y))
			}
		}
		var raw bytes.Buffer
		if err = jpeg.Encode(&raw, side, &jpeg.Options{Quality: 90}); err == nil {
			buf.Write(raw.Bytes()[:2])
			buf.Write(exifSegment(binary.BigEndian, 6))
			buf.Write(raw.Bytes()[2:])
		}
	default:
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// accentTheme overrides the primary-derived colours of a base theme:
// translucent primary for selection and focus, and white or near-black text
// on the accent, whichever contrasts more.
type accentTheme struct {
	fyne.Theme
	primary, onPrimary color.NRGBA
	selection, focus   uint8
}

func (a accentTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	c := a.primary
	switch n {
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return c
	case theme.ColorNameForegroundOnPrimary:
		return a.onPrimary
	case theme.ColorNameSelection:
		c.A = a.selection
		return c
	case theme.ColorNameFocus:
		c.A = a.focus
		return c
	}
	return a.Theme.Color(n, v)
}

// withShotAccent applies XFP_SHOT_PRIMARY, if set, on top of base.
func withShotAccent(t *testing.T, base fyne.Theme, dark bool) fyne.Theme {
	spec := os.Getenv("XFP_SHOT_PRIMARY")
	if spec == "" {
		return base
	}
	parts := strings.Split(spec, ",")
	hex := parts[0]
	if dark && len(parts) > 1 {
		hex = parts[1]
	}
	v, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil || len(strings.TrimPrefix(hex, "#")) != 6 {
		t.Fatalf("XFP_SHOT_PRIMARY: want rrggbb[,rrggbb], got %q", spec)
	}
	primary := color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
	white, ink := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, color.NRGBA{R: 0x1a, G: 0x0b, B: 0x2e, A: 0xff}
	onPrimary := white
	if contrastRatio(ink, primary) > contrastRatio(white, primary) {
		onPrimary = ink
	}
	at := accentTheme{Theme: base, primary: primary, onPrimary: onPrimary, selection: 0x38, focus: 0x1f}
	if dark {
		at.selection, at.focus = 0x40, 0x26
	}
	return at
}
