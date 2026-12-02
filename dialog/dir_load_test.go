package dialog

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
)

// rawLister is a lister that skips storage.ListerForURI's readability check,
// so a test can point the dialog at a folder that cannot be listed.
type rawLister struct{ fyne.URI }

func (l rawLister) List() ([]fyne.URI, error) { return storage.List(l.URI) }

func lockedTree(t *testing.T, names ...string) (root, locked string) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	root = makeTree(t, append([]string{"locked/"}, names...)...)
	locked = filepath.Join(root, "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	return root, locked
}

func indexOfName(d *fileDialog, name string) int {
	for i, u := range d.fileList.filtered {
		if u.Name() == name {
			return i
		}
	}
	return -1
}

func TestLoadDir_AsyncLastNavigationWins(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "first/a.txt", "second/b.txt", "start/c.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, filepath.Join(root, "start"))

	first := listerFor(t, filepath.Join(root, "first"))
	second := listerFor(t, filepath.Join(root, "second"))

	// Collect the background listings instead of running them, then complete
	// them out of order: the first result arrives late, as from a slow mount.
	var pending []func()
	origStart := startAsync
	startAsync = func(fn func()) { pending = append(pending, fn) }
	t.Cleanup(func() { startAsync = origStart })

	var committed []string
	d.loadDir(first, loadRequest{kind: loadNavigate, onCommitted: func() { committed = append(committed, "first") }})
	d.loadDir(second, loadRequest{kind: loadNavigate, onCommitted: func() { committed = append(committed, "second") }})
	if len(pending) != 2 {
		t.Fatalf("expected two background listings, got %d", len(pending))
	}
	if nativePath(d.dir) != filepath.Join(root, "start") {
		t.Fatal("nothing may change before a listing completes")
	}

	pending[1]()
	pending[0]()
	if len(committed) != 1 || committed[0] != "second" {
		t.Fatalf("only the latest navigation may commit, committed %v", committed)
	}
	if d.dir.Path() != second.Path() {
		t.Fatalf("expected to end in %s, got %s", second.Path(), d.dir.Path())
	}
	if got := filteredNames(d); len(got) != 1 || got[0] != "b.txt" {
		t.Fatalf("expected the second folder's listing, got %v", got)
	}
}

func TestLoadDir_StaleResultIsDropped(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a/x.txt", "b/y.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, filepath.Join(root, "a"))

	stale := d.loadGen
	d.SetLocation(listerFor(t, filepath.Join(root, "b")))
	snap, err := listDirectory(listerFor(t, filepath.Join(root, "a")), listOptions{})
	if err != nil {
		t.Fatal(err)
	}
	d.finishLoad(stale, snap.dir, loadRequest{kind: loadNavigate}, snap, nil)
	if nativePath(d.dir) != filepath.Join(root, "b") {
		t.Fatalf("a stale result replaced the current folder: %s", d.dir.Path())
	}
}

func TestNavigateIntoUnreadableFolder_KeepsListingAndShowsBanner(t *testing.T) {
	root, _ := lockedTree(t, "a.txt", "b.txt")
	w := newTestWindow(t)

	callbacks := 0
	d := NewFileOpen(func(rs []fyne.URIReadCloser, err error) { closeReaders(rs, err); callbacks++ }, w, true).(*fileDialog)
	showDialogAt(t, d, root)
	d.Select(indexOfName(d, "a.txt"))
	before := filteredNames(d)

	// Double-click the locked folder the way a user would. It used to be
	// classified as a file and handed to OpenSelection, which closed the
	// dialog with no readers.
	id := indexOfName(d, "locked")
	item := newFileItem(d, d.fileList.getZoom)
	item.lookup = d.fileList.entry
	item.clicks = d.fileList.clicks
	item.id = id
	item.setURI(d.fileList.filtered[id], GridView)
	click := &desktop.MouseEvent{Button: desktop.MouseButtonPrimary}
	item.MouseUp(click)
	item.MouseUp(click)

	if callbacks != 0 {
		t.Fatalf("opening an unreadable folder must not confirm the dialog, got %d callbacks", callbacks)
	}
	if nativePath(d.dir) != root {
		t.Fatalf("a failed navigation must not move the dialog, now in %s", d.dir.Path())
	}
	if got := filteredNames(d); len(got) != len(before) {
		t.Fatalf("the previous listing should stay, got %v", got)
	}
	if !d.bannerBox.Visible() {
		t.Fatal("expected the error banner")
	}
	if want := "Can’t open “locked”: Permission denied"; d.banner.message.Text != want {
		t.Fatalf("banner = %q, want %q", d.banner.message.Text, want)
	}
	if !d.fileList.entry(d.fileList.filtered[id]).unreadable {
		t.Fatal("the folder should be marked unreadable")
	}

	// The next successful navigation clears the banner.
	d.SetLocation(listerFor(t, root))
	if d.bannerBox.Visible() {
		t.Fatal("a successful load should hide the banner")
	}
}

func TestLoadDir_FirstLoadFailureShowsErrorStateAndRetries(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "other.txt")
	missing := filepath.Join(root, "later")

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.dir = rawLister{storage.NewFileURI(missing)}
	d.Show()
	t.Cleanup(d.Hide)

	if nativePath(d.dir) != missing {
		t.Fatalf("with nothing else to show, the failed folder becomes the location, got %s", d.dir.Path())
	}
	if d.contentState.kind != stateError || d.contentState.title.Text != "Can’t open “later”" ||
		d.contentState.caption.String() != "Folder not found" {
		t.Fatalf("expected the error state, got kind %d %q / %q", d.contentState.kind, d.contentState.title.Text, d.contentState.caption.String())
	}
	if d.bannerBox.Visible() {
		t.Fatal("the error state replaces the listing; no banner as well")
	}

	if err := os.MkdirAll(filepath.Join(missing, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.contentState.button.OnTapped() // Try Again
	if d.contentState.Visible() || d.lastLoadErr != nil {
		t.Fatal("a successful retry should clear the error state")
	}
	if got := filteredNames(d); len(got) != 1 || got[0] != "sub" {
		t.Fatalf("retry should list the folder, got %v", got)
	}
}

func TestContentState_Variants(t *testing.T) {
	w := newTestWindow(t)

	t.Run("empty", func(t *testing.T) {
		d := NewFileOpen(closeReaders, w, true).(*fileDialog)
		showDialogAt(t, d, makeTree(t, "empty/"))
		d.SetLocation(listerFor(t, filepath.Join(d.dir.Path(), "empty")))
		if d.contentState.kind != stateEmpty || d.contentState.title.Text != "This folder is empty" {
			t.Fatalf("got kind %d %q", d.contentState.kind, d.contentState.title.Text)
		}
		if d.contentState.button.Visible() {
			t.Fatal("open mode offers no New Folder action in the empty state")
		}
	})

	t.Run("empty save mode offers New Folder", func(t *testing.T) {
		d := NewFileSave(func(fyne.URIWriteCloser, error) {}, w).(*fileDialog)
		showDialogAt(t, d, t.TempDir())
		if d.contentState.kind != stateEmpty || !d.contentState.button.Visible() || d.contentState.button.Text != "New Folder" {
			t.Fatalf("got kind %d, button %q visible=%v", d.contentState.kind, d.contentState.button.Text, d.contentState.button.Visible())
		}
	})

	t.Run("only hidden", func(t *testing.T) {
		d := NewFileOpen(closeReaders, w, true).(*fileDialog)
		d.showHidden = false
		showDialogAt(t, d, makeTree(t, ".secret"))
		if d.contentState.kind != stateOnlyHidden {
			t.Fatalf("got kind %d", d.contentState.kind)
		}
		d.contentState.button.OnTapped() // Show Hidden Files
		t.Cleanup(func() { fyne.CurrentApp().Preferences().SetBool(showHiddenKey, false) })
		if !d.showHidden || d.contentState.Visible() || len(d.fileList.filtered) != 1 {
			t.Fatalf("Show Hidden Files should reveal the item, showHidden=%v visible=%v", d.showHidden, d.contentState.Visible())
		}
	})

	t.Run("filtered out", func(t *testing.T) {
		d := NewFileOpen(closeReaders, w, true).(*fileDialog)
		showDialogAt(t, d, makeTree(t, "a.txt", "b.txt"))
		d.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		if d.contentState.kind != stateFilteredOut || d.contentState.caption.String() != "2 files hidden by the file type filter" {
			t.Fatalf("got kind %d %q", d.contentState.kind, d.contentState.caption.String())
		}
	})

	t.Run("no results and Clear Search", func(t *testing.T) {
		d := NewFileOpen(closeReaders, w, true).(*fileDialog)
		showDialogAt(t, d, makeTree(t, "a.txt", "b.txt"))
		if d.contentState.Visible() {
			t.Fatal("no state while items are listed")
		}
		d.searchEntry.SetText("zzzzqqq")
		if d.contentState.kind != stateNoResults || d.contentState.title.Text != "No results for “zzzzqqq”" {
			t.Fatalf("got kind %d %q", d.contentState.kind, d.contentState.title.Text)
		}
		d.contentState.button.OnTapped() // Clear Search
		if d.searchEntry.Text != "" || d.contentState.Visible() || len(d.fileList.filtered) != 2 {
			t.Fatalf("Clear Search should restore the listing, text=%q", d.searchEntry.Text)
		}
		if got := w.Canvas().Focused(); got != fyne.Focusable(d.fileList.grid) {
			t.Fatalf("Clear Search should focus the file view, got %T", got)
		}
	})

	t.Run("loading", func(t *testing.T) {
		d := NewFileOpen(closeReaders, w, true).(*fileDialog)
		showDialogAt(t, d, makeTree(t, "a.txt"))
		d.loading = true
		d.updateContentState()
		if d.contentState.kind != stateLoading || !d.contentState.activity.Visible() || !d.contentState.dim.Visible() {
			t.Fatal("expected the loading state over the listing")
		}
		d.stopLoadingIndicator()
		if d.contentState.Visible() {
			t.Fatal("stopping the indicator should hide the loading state")
		}
	})
}

func TestReload_PreservesSelectionCursorAndScroll(t *testing.T) {
	w := newTestWindow(t)
	names := []string{".dot"}
	for i := 0; i < 40; i++ {
		names = append(names, fmt.Sprintf("file%02d.txt", i))
	}
	root := makeTree(t, names...)

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.view = ListView
	d.showHidden = false
	showDialogAt(t, d, root)
	t.Cleanup(func() { fyne.CurrentApp().Preferences().SetBool(showHiddenKey, false) })

	d.SelectMultiple([]int{20, 21, 25})
	d.fileList.setKeyboardHighlight(25)
	d.fileList.list.ScrollToOffset(300)
	offset := d.fileList.currentScrollOffset()
	if offset <= 0 {
		t.Fatal("the list should be scrolled for this test to mean anything")
	}
	selected := []fyne.URI{d.fileList.filtered[20], d.fileList.filtered[21], d.fileList.filtered[25]}
	cursor := d.fileList.cursorKey()

	d.setShowHidden(true) // ".dot" now sorts first, shifting every index

	for _, u := range selected {
		if !d.IsSelected(u) {
			t.Fatalf("%s lost its selection across the reload", u.Name())
		}
	}
	if len(d.selected) != 3 {
		t.Fatalf("expected 3 selected, got %d", len(d.selected))
	}
	if got := d.fileList.cursorKey(); got != cursor {
		t.Fatalf("the cursor should stay on its item, got %s want %s", got, cursor)
	}
	if got := d.fileList.currentScrollOffset(); got != offset {
		t.Fatalf("scroll offset = %v, want %v", got, offset)
	}
	if d.anchorIndex() != indexOfName(d, selected[2].Name()) {
		t.Fatal("the Shift anchor should follow its item")
	}
}

func TestSetLocation_ClearsSearchOnlyWhenTheFolderOpens(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "target/x.txt", "find-me.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)

	d.searchEntry.SetText("find")
	d.SetLocation(rawLister{storage.NewFileURI(filepath.Join(root, "missing"))})
	if d.searchEntry.Text != "find" || len(d.fileList.filtered) != 1 {
		t.Fatalf("a failed navigation keeps the search, text=%q listed=%v", d.searchEntry.Text, filteredNames(d))
	}
	if !d.bannerBox.Visible() {
		t.Fatal("a failed navigation should explain itself")
	}

	d.SetLocation(listerFor(t, filepath.Join(root, "target")))
	if d.searchEntry.Text != "" || d.fileList.activeFilter != "" {
		t.Fatalf("opening a folder clears the search, got %q", d.searchEntry.Text)
	}
	if got := filteredNames(d); len(got) != 1 || got[0] != "x.txt" {
		t.Fatalf("the new folder should be listed unfiltered, got %v", got)
	}
}

func TestSetLocationBeforeShow_StartsThere(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "start/s.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.SetLocation(listerFor(t, filepath.Join(root, "start")))
	d.Show()
	t.Cleanup(d.Hide)

	if got := filteredNames(d); len(got) != 1 || got[0] != "s.txt" {
		t.Fatalf("the dialog should open in the folder set before Show, got %v", got)
	}
}

func TestReloadRevealing_SelectsTheNewFolderWithoutRenamingSave(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt", "b.txt", "c.txt")
	d := NewFileSave(func(fyne.URIWriteCloser, error) {}, w).(*fileDialog)
	d.SetFileName("report.txt")
	showDialogAt(t, d, root)

	path := filepath.Join(root, "New Stuff")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	d.reloadRevealing(storage.NewFileURI(path).String())

	id := indexOfName(d, "New Stuff")
	if id < 0 || !d.IsSelected(d.fileList.filtered[id]) || len(d.selected) != 1 {
		t.Fatalf("the new folder should be the selection, id=%d selected=%d", id, len(d.selected))
	}
	if d.fileList.keyboardFocus != id {
		t.Fatalf("the cursor should be on the new folder, got %d want %d", d.fileList.keyboardFocus, id)
	}
	if d.saveName.Text != "report.txt" {
		t.Fatalf("revealing a folder must not overwrite the file name, got %q", d.saveName.Text)
	}
}

func TestSortPreferences_PersistAndDriveTheToolbar(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "big.bin", "small.bin", "dir/")
	if err := os.WriteFile(filepath.Join(root, "big.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)
	// Size starts largest first, its natural direction.
	runMenuItem(t, d.sortMenu(), "Size")
	assertFileOrder(t, d.fileList.filtered, "dir", "big.bin", "small.bin")
	d.setFoldersFirst(false)
	assertFileOrder(t, d.fileList.filtered, "big.bin", "small.bin", "dir")

	// A new dialog starts with the remembered order.
	d2 := NewFileOpen(closeReaders, w, true).(*fileDialog)
	if d2.sortOrder != SortSizeDesc || d2.foldersFirst {
		t.Fatalf("prefs not restored: order %d foldersFirst %v", d2.sortOrder, d2.foldersFirst)
	}
	d.Hide()
	showDialogAt(t, d2, root)
	if got := d2.header.sort.Text; got != "Size ↓" {
		t.Fatalf("the sort button should show the remembered order, got %q", got)
	}
	assertFileOrder(t, d2.fileList.filtered, "big.bin", "small.bin", "dir")

	// Corrupt prefs fall back to the default.
	fyne.CurrentApp().Preferences().SetInt(sortOrderKey, 99)
	d3 := NewFileOpen(closeReaders, w, true).(*fileDialog)
	if d3.sortOrder != SortNameAsc {
		t.Fatalf("invalid stored order should fall back to name, got %d", d3.sortOrder)
	}
}

func TestShow_ResumesNavigationStillInFlight(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "target/t.txt")

	var pending []func()
	origStart := startAsync
	startAsync = func(fn func()) { pending = append(pending, fn) }
	t.Cleanup(func() { startAsync = origStart })

	// MinSize builds the UI, so this SetLocation starts a real (async) load
	// that has not finished when Show runs.
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.MinSize()
	d.SetLocation(listerFor(t, filepath.Join(root, "target")))
	d.Show()
	t.Cleanup(d.Hide)

	for _, fn := range pending {
		fn()
	}
	if got := nativePath(d.dir); got != filepath.Join(root, "target") {
		t.Fatalf("Show must not replace the requested folder with the old one, got %s", got)
	}
}

func TestSidebarPickOfUnreadablePlace_RestoresHighlight(t *testing.T) {
	root, locked := lockedTree(t, "a.txt")
	w := newTestWindow(t)
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)

	d.sidebar.setRows(buildSidebarRows([]sidebarRow{
		{kind: rowPlace, title: "Here", uri: storage.NewFileURI(root), available: true},
		{kind: rowBookmark, title: "Locked", uri: storage.NewFileURI(locked), available: true},
	}))
	here, lockedRow := 1, 3 // after the Places and Bookmarks headers
	if d.sidebar.list.active != here {
		t.Fatalf("the sidebar should mark the folder shown, marked row %d", d.sidebar.list.active)
	}

	test.Tap(d.sidebar.list.items[lockedRow].(*sidebarItem)) // the user picks the unreadable place
	if !d.bannerBox.Visible() || nativePath(d.dir) != root {
		t.Fatalf("a failed pick should keep the folder and show the banner, in %s", d.dir.Path())
	}
	// The sidebar must not claim we are in the place that failed to open.
	if d.sidebar.list.active != here {
		t.Fatalf("the highlight should have returned to the folder still shown, on row %d", d.sidebar.list.active)
	}
}

func TestReloadDuringNavigation_KeepsNavigating(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "start/s.txt", "target/t.txt", "target/.h")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.showHidden = false
	showDialogAt(t, d, filepath.Join(root, "start"))
	t.Cleanup(func() { fyne.CurrentApp().Preferences().SetBool(showHiddenKey, false) })

	var pending []func()
	origStart := startAsync
	startAsync = func(fn func()) { pending = append(pending, fn) }
	t.Cleanup(func() { startAsync = origStart })

	d.SetLocation(listerFor(t, filepath.Join(root, "target")))
	// Toggling hidden files while the target is still listing must not
	// re-list (and stay in) the folder being left.
	d.setShowHidden(true)
	for _, fn := range pending {
		fn()
	}
	if got := nativePath(d.dir); got != filepath.Join(root, "target") {
		t.Fatalf("the navigation was lost, ended in %s", got)
	}
	if got := filteredNames(d); len(got) != 2 {
		t.Fatalf("the target should be listed with hidden files, got %v", got)
	}
}

func TestListedChildPath(t *testing.T) {
	if got := listedChildPath("/home/u", "New Folder"); got != "/home/u/New Folder" {
		t.Fatalf("got %q", got)
	}
	if got := listedChildPath("//server/share", "x"); got != "//server/share/x" {
		t.Fatalf("UNC children keep their double slash, got %q", got)
	}
}

func TestSetViewBeforeShow_StartsInThatView(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt")
	for _, view := range []ViewLayout{ListView, GridView} {
		d := NewFileOpen(closeReaders, w, true).(FileDialog)
		d.SetLocation(listerFor(t, root))
		d.SetView(view) // before Show: the list is not built yet
		d.Show()
		fd := d.(*fileDialog)
		if fd.GetView() != view || fd.fileList.view != view {
			t.Fatalf("SetView(%v) before Show: dialog opened in %v", view, fd.fileList.view)
		}
		d.Hide()
	}
}

// The thumbnail manager is shared with the host app (Request) and other
// dialogs: navigating or closing a dialog must not drop their queued jobs.
func TestDialogNavigation_KeepsOtherRequestersThumbnails(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a/x.txt", "b/y.txt")
	shared := GetThumbnailManager()
	gate := newGatedDecoder()
	m := &ThumbnailManager{workerCount: 1, decode: gate.decode}
	instance = m
	t.Cleanup(func() { instance = shared })

	imgs := touchFiles(t, t.TempDir(), "busy.png", "host.png")
	m.Request(storage.NewFileURI(imgs[0]), func(image.Image, bool) {})
	<-gate.started // the only worker is busy, so host.png stays queued
	delivered := make(chan struct{})
	m.Request(storage.NewFileURI(imgs[1]), func(image.Image, bool) { close(delivered) })

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, filepath.Join(root, "a"))
	d.navigateTo(listerFor(t, filepath.Join(root, "b")), loadRequest{})
	d.Hide()

	close(gate.release)
	select {
	case <-delivered:
	case <-time.After(10 * time.Second):
		t.Fatal("the host's queued thumbnail was dropped by the dialog")
	}
}

// The empty state's and the banner's buttons are reachable with Tab; there
// Return presses them and Escape still closes the dialog.
func TestContentStateButton_KeepsTheKeyboard(t *testing.T) {
	w := newTestWindow(t)
	d := NewFileSave(func(fyne.URIWriteCloser, error) {}, w).(*fileDialog)
	showDialogAt(t, d, t.TempDir())
	c := d.focusCanvas()
	c.Focus(d.contentState.button)
	d.contentState.button.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if d.overlay == nil {
		t.Fatal("Return on New Folder should open the New Folder dialog")
	}
	d.overlay.Hide()
	d.overlay = nil

	c.Focus(d.banner.dismiss)
	d.banner.dismiss.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if d.shown {
		t.Fatal("Escape on a focused button should close the dialog")
	}
}

// A folder dialog shows a folder's files muted, so the right folder can be
// told by its contents (ffmpeg.exe beside the folders), but a file is never
// selected, and double-clicking one must not choose the folder shown.
func TestFolderDialog_FilesAreShownButInert(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "ffmpeg.exe", "sub/")

	callbacks := 0
	d := NewFolderOpen(func(fyne.ListableURI, error) { callbacks++ }, w).(*fileDialog)
	showDialogAt(t, d, root)

	id := indexOfName(d, "ffmpeg.exe")
	if id < 0 || d.contentState.Visible() {
		t.Fatalf("the file should be listed, got %v (content state visible %v)", filteredNames(d), d.contentState.Visible())
	}
	d.Select(id)
	d.ToggleSelection(id)
	if len(d.selected) != 0 {
		t.Fatalf("a file was selected in a folder dialog: %v", d.selected)
	}

	item := newFileItem(d, d.fileList.getZoom)
	item.lookup = d.fileList.entry
	item.clicks = d.fileList.clicks
	item.id = id
	item.setURI(d.fileList.filtered[id], ListView)
	click := &desktop.MouseEvent{Button: desktop.MouseButtonPrimary}
	item.MouseUp(click)
	item.MouseUp(click)
	if callbacks != 0 || item.look != lookUnusable {
		t.Fatalf("double-clicking a file chose the folder (callbacks %d) or it is not muted (look %d)", callbacks, item.look)
	}

	d.Select(indexOfName(d, "sub"))
	if len(d.selected) != 1 {
		t.Fatal("folders stay selectable")
	}
	// Moving onto a file leaves the folder: Enter must not open it.
	d.Select(id)
	if len(d.selected) != 0 {
		t.Fatalf("selecting a file keeps the folder it left selected: %v", d.selected)
	}
	// Nothing selected and the cursor on a file: the arrow must move on,
	// not be swallowed trying to select the file.
	d.fileList.keyboardFocus = id
	if d.fileList.selectCursorIfNothingSelected() {
		t.Fatal("an arrow key on a muted file was swallowed")
	}
}

// A muted file is not a second search match: Return still enters the only
// folder that matches.
func TestFolderDialog_SearchReturnIgnoresMutedFiles(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "Reports/", "Reports.pdf")
	d := NewFolderOpen(func(fyne.ListableURI, error) {}, w).(*fileDialog)
	showDialogAt(t, d, root)
	d.searchEntry.SetText("Reports")
	d.submitSearch(d.searchEntry.Text)
	if nativePath(d.dir) != filepath.Join(root, "Reports") {
		t.Fatalf("Return should enter Reports, at %s", d.dir.Path())
	}
}
