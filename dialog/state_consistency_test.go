package dialog

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/widget"
)

// makeTree creates the given entries under a fresh temp dir. Names ending in
// "/" become directories; everything else becomes a small file.
func makeTree(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if name[len(name)-1] == '/' {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", name, err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return root
}

func listerFor(t *testing.T, path string) fyne.ListableURI {
	t.Helper()
	l, err := storage.ListerForURI(storage.NewFileURI(path))
	if err != nil {
		t.Fatalf("lister for %s: %v", path, err)
	}
	return l
}

// showDialogAt shows d as a real modal overlay on a test window, starting in
// root, so focus, overlays and the canvas key hooks behave as in the app.
func showDialogAt(t *testing.T, d *fileDialog, root string) {
	t.Helper()
	d.dir = listerFor(t, root)
	d.Show()
	t.Cleanup(d.Hide)
}

func newTestWindow(t *testing.T) fyne.Window {
	t.Helper()
	a := test.NewTempApp(t)
	w := a.NewWindow("Test")
	w.SetContent(container.NewStack(widget.NewLabel("parent")))
	w.Resize(fyne.NewSize(1000, 700))
	return w
}

func filteredNames(d *fileDialog) []string {
	names := make([]string, len(d.fileList.filtered))
	for i, u := range d.fileList.filtered {
		names[i] = u.Name()
	}
	return names
}

func TestFileItem_ShowThumbnailAfterLayoutSizesImage(t *testing.T) {
	test.NewTempApp(t)

	for _, view := range []ViewLayout{GridView, ListView} {
		item := newFileItem(&mockPicker{}, func() float32 { return 1.0 }, calculateItemSizeWithZoom)
		item.setURI(storage.NewFileURI("/tmp/sample.png"), view)

		// Lay the cell out first, as the list does, then deliver a thumbnail the
		// way the async loader does: after layout, with no further Layout pass.
		cell := fyne.NewSize(140, 180)
		item.Resize(cell)
		test.WidgetRenderer(item).Layout(cell)
		item.showThumbnail(image.NewRGBA(image.Rect(0, 0, 200, 100)))

		// The image object takes the thumbnail's own 2:1 shape inside the
		// icon square, so rounded corners follow the picture.
		wantPos, wantSize := thumbnailRect(cell, view, 1.0, fyne.NewSize(200, 100))
		if _, box := iconRect(cell, view, 1.0); wantSize != fyne.NewSize(box.Width, box.Width/2) {
			t.Fatalf("view %d: fitted rect %v does not fill the icon width %v", view, wantSize, box.Width)
		}
		if got := item.thumbnail.Size(); got != wantSize {
			t.Fatalf("view %d: thumbnail size = %v, want fitted rect %v", view, got, wantSize)
		}
		if got := item.thumbnail.Position(); got != wantPos {
			t.Fatalf("view %d: thumbnail position = %v, want %v", view, got, wantPos)
		}
		if !item.thumbnail.Visible() || item.icon.Visible() {
			t.Fatalf("view %d: thumbnail should replace the icon", view)
		}

		// A later layout pass keeps the fitted rect (mockPicker always
		// reports the grid view to Layout).
		if view == GridView {
			test.WidgetRenderer(item).Layout(cell)
			if got := item.thumbnail.Size(); got != wantSize {
				t.Fatalf("relayout changed thumbnail size to %v", got)
			}
		}

		// Showing another file resets the thumbnail.
		item.setURI(storage.NewFileURI("/tmp/notes.txt"), view)
		if item.thumbnail.Visible() || !item.thumbPx.IsZero() {
			t.Fatalf("view %d: thumbnail survived a change of file", view)
		}
	}
}

func TestIconRect_CentresGridIconAndListIcon(t *testing.T) {
	test.NewTempApp(t)

	pos, size := iconRect(fyne.NewSize(200, 180), GridView, 1.5)
	if size.Width != fileIconSize*1.5 || size.Height != size.Width {
		t.Fatalf("grid icon should be a %vpx square, got %v", fileIconSize*1.5, size)
	}
	if pos.X != (200-size.Width)/2 {
		t.Fatalf("grid icon should be centred horizontally, got x=%v", pos.X)
	}

	pos, size = iconRect(fyne.NewSize(400, 40), ListView, 1.0)
	if size.Width != fileInlineIconSize {
		t.Fatalf("list icon should be %vpx, got %v", fileInlineIconSize, size)
	}
	if pos.Y != (40-size.Height)/2 {
		t.Fatalf("list icon should be centred vertically, got y=%v", pos.Y)
	}
}

func TestLoadPrefs_DefaultZoomIsOne(t *testing.T) {
	w := newTestWindow(t)

	d := NewFileOpen(closeReaders, w, false).(*fileDialog)
	if got := d.zoomScale(); got != 1.0 {
		t.Fatalf("fresh preferences should start at zoom 1.0, got %v", got)
	}
	if d.view != GridView {
		t.Fatalf("fresh preferences should start in grid view, got %v", d.view)
	}

	// A stored preference still wins over the fallback.
	fyne.CurrentApp().Preferences().SetInt(zoomLevelKey, 0)
	fyne.CurrentApp().Preferences().SetInt(viewLayoutKey, int(ListView))
	d = NewFileOpen(closeReaders, w, false).(*fileDialog)
	if got := d.zoomScale(); got != zoomLevels[0] {
		t.Fatalf("stored zoom level should be honoured, got %v", got)
	}
	if d.view != ListView {
		t.Fatalf("stored view should be honoured, got %v", d.view)
	}
}

func TestFileList_SetFilesKeepsActiveSearch(t *testing.T) {
	test.NewTempApp(t)

	fl := newFileList(&mockPicker{})
	fl.setFilter("png")
	fl.setFiles([]fyne.URI{
		storage.NewFileURI("/tmp/a.png"),
		storage.NewFileURI("/tmp/b.txt"),
		storage.NewFileURI("/tmp/c.png"),
	})

	if len(fl.filtered) != 2 {
		t.Fatalf("reloading must keep the active search applied, got %d items", len(fl.filtered))
	}
	for _, u := range fl.filtered {
		if filepath.Ext(u.Name()) != ".png" {
			t.Fatalf("unexpected item %q survived the search", u.Name())
		}
	}
}

func TestFileDialog_ShowHiddenToggleKeepsSearch(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.png", "b.txt", ".c.png", ".d.txt")

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)

	d.searchEntry.SetText("png")
	d.setShowHidden(true)
	t.Cleanup(func() { fyne.CurrentApp().Preferences().SetBool(showHiddenKey, false) })

	got := filteredNames(d)
	if len(got) != 2 {
		t.Fatalf("toggling hidden files during a search should list only matches, got %v", got)
	}
	for _, name := range got {
		if filepath.Ext(name) != ".png" {
			t.Fatalf("non-matching %q listed after hidden toggle", name)
		}
	}
}

func TestFileDialog_SearchPrunesHiddenSelection(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "main.go", "photo.png", "shot.png")

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)

	// Select main.go and photo.png, anchoring on main.go.
	mainIdx := d.fileList.indexOf(storage.NewFileURI(filepath.Join(root, "main.go")).String())
	photoIdx := d.fileList.indexOf(storage.NewFileURI(filepath.Join(root, "photo.png")).String())
	d.Select(photoIdx)
	d.ToggleSelection(mainIdx)

	d.searchEntry.SetText("png")

	if len(d.selected) != 1 {
		t.Fatalf("search should drop hidden items from the selection, got %d selected", len(d.selected))
	}
	if !d.IsSelected(storage.NewFileURI(filepath.Join(root, "photo.png"))) {
		t.Fatal("visible selected item should stay selected")
	}
	if d.anchorIndex() != -1 || d.anchorKey != "" {
		t.Fatalf("anchor on a hidden item should be cleared, got %q", d.anchorKey)
	}
	if got := d.fileName.Text; got != "photo.png" {
		t.Fatalf("footer should reflect the pruned selection, got %q", got)
	}
}

func TestFileDialog_AnchorFollowsItemAcrossSort(t *testing.T) {
	d := newKeyboardNavDialog(t, "a.txt", "b.txt", "c.txt", "d.txt", "e.txt")

	// Click b.txt: select it and park the keyboard cursor on it.
	d.Select(1)
	d.fileList.setKeyboardHighlight(1)
	d.fileList.setSortOrder(sortByName, false)

	// Descending: e d c b a. The anchor (b.txt) is now at index 3, and the
	// keyboard cursor followed it there.
	if got := d.anchorIndex(); got != 3 {
		t.Fatalf("anchor should follow b.txt to index 3 after sorting, got %d", got)
	}
	if got := d.fileList.keyboardFocus; got != 3 {
		t.Fatalf("keyboard cursor should follow the selected item, got %d", got)
	}

	d.ExtendSelection(4) // a.txt
	if got := selectedIndices(d); !equalInts(got, []int{3, 4}) {
		t.Fatalf("shift-extend should range from the remapped anchor, got %v", got)
	}
}

func TestFileList_FirstArrowAfterFolderChangeSelectsCursor(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "d0/", "d1/", "d2/", "d3/", "d4/", "d5/", "d6/x.txt", "d6/y.txt", "d6/z.txt", "d7/")

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.view = ListView
	showDialogAt(t, d, root)

	// Enter folder d6 from row 6 with the keyboard.
	d.Select(6)
	d.focusFileList(6)
	d.fileList.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if got := d.dir.Name(); got != "d6" {
		t.Fatalf("Return should enter d6, now in %q", got)
	}
	if len(d.selected) != 0 {
		t.Fatalf("entering a folder should clear the selection, got %d", len(d.selected))
	}

	// The first Down selects the item under the cursor (item 0), not item 1
	// and certainly not row 7 of the previous listing.
	d.fileList.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	if got := selectedIndices(d); !equalInts(got, []int{0}) {
		t.Fatalf("first Down after entering a folder should select item 0, got %v", got)
	}
	if got := w.Canvas().Focused(); got != d.fileList.list {
		t.Fatalf("focus should stay on the file list, got %T", got)
	}

	d.fileList.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	if got := selectedIndices(d); !equalInts(got, []int{1}) {
		t.Fatalf("the next Down should move on to item 1, got %v", got)
	}
}

func TestSidebar_SyncSelectionDoesNotReenterSetLocation(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "place/a.txt", "other/b.txt")

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, filepath.Join(root, "other"))

	// Folders are read with os.ReadDir in the background, so count listings
	// by the load generation (one per loadDir) rather than List calls.
	place := listerFor(t, filepath.Join(root, "place"))
	d.sidebar.setRows(buildSidebarRows([]sidebarRow{{kind: rowPlace, title: "Place", uri: place, available: true}}))

	// Programmatic navigation to a sidebar location highlights the entry
	// without the highlight navigating (and listing) a second time.
	before := d.loadGen
	d.SetLocation(place)
	if lists := d.loadGen - before; lists != 1 {
		t.Fatalf("SetLocation to a sidebar location should list it once, listed %d times", lists)
	}

	// A user pick in the sidebar lists once and hands focus to the file view.
	d.SetLocation(listerFor(t, filepath.Join(root, "other")))
	before = d.loadGen
	test.Tap(d.sidebar.list.items[1].(*sidebarItem))
	if lists := d.loadGen - before; lists != 1 {
		t.Fatalf("a sidebar pick should list the folder once, listed %d times", lists)
	}
	if got := w.Canvas().Focused(); got != fyne.Focusable(d.fileList.grid) {
		t.Fatalf("a sidebar pick should focus the file view, got %T", got)
	}
}

// activationPicker records double-click activations.
type activationPicker struct {
	mockPicker
	locations int
	opens     int
}

func (a *activationPicker) SetLocation(fyne.ListableURI) { a.locations++ }
func (a *activationPicker) OpenSelection()               { a.opens++ }

func TestFileItem_DoubleClickRequiresSameURI(t *testing.T) {
	test.NewTempApp(t)
	root := makeTree(t, "first.txt", "second.txt")

	picker := &activationPicker{}
	shared := &clickTracker{}
	item := newFileItem(picker, func() float32 { return 1.0 }, calculateItemSizeWithZoom)
	item.clicks = shared
	click := &desktop.MouseEvent{Button: desktop.MouseButtonPrimary}

	// A cell recycled for another file between the two clicks must not turn
	// them into a double-click.
	item.setURI(storage.NewFileURI(filepath.Join(root, "first.txt")), ListView)
	item.MouseUp(click)
	item.setURI(storage.NewFileURI(filepath.Join(root, "second.txt")), ListView)
	item.MouseUp(click)
	if picker.opens != 0 {
		t.Fatalf("clicks on different files must not activate, got %d opens", picker.opens)
	}

	// The same file twice in quick succession activates, once.
	item.MouseUp(click)
	if picker.opens != 1 {
		t.Fatalf("a double-click on one file should activate it once, got %d", picker.opens)
	}
	item.MouseUp(click)
	if picker.opens != 1 {
		t.Fatalf("a third click should start a new pair, got %d opens", picker.opens)
	}

	// The tracker is shared across cells: two cells showing the same file
	// (e.g. after a re-layout) still pair up.
	other := newFileItem(picker, func() float32 { return 1.0 }, calculateItemSizeWithZoom)
	other.clicks = shared
	other.setURI(storage.NewFileURI(filepath.Join(root, "second.txt")), ListView)
	other.MouseUp(click)
	if picker.opens != 2 {
		t.Fatalf("the shared tracker should pair clicks across cells, got %d opens", picker.opens)
	}
}

func TestClickTracker_ExpiresAfterDelay(t *testing.T) {
	var c clickTracker
	start := time.Now()
	if c.register("file:///a", start, 300*time.Millisecond) {
		t.Fatal("a single click is not a double-click")
	}
	if c.register("file:///a", start.Add(400*time.Millisecond), 300*time.Millisecond) {
		t.Fatal("clicks further apart than the delay are not a double-click")
	}
	if !c.register("file:///a", start.Add(500*time.Millisecond), 300*time.Millisecond) {
		t.Fatal("two quick clicks on the same file are a double-click")
	}
}

func TestTypedKeyHook_IgnoredWhenOtherOverlayOnTop(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt", "b.txt")

	opened := 0
	d := NewFileOpen(func(rs []fyne.URIReadCloser, err error) { closeReaders(rs, err); opened++ }, w, false).(*fileDialog)
	showDialogAt(t, d, root)
	d.Select(0)

	// A form (e.g. New Folder) stacked above the picker, with nothing focused.
	form := widget.NewModalPopUp(widget.NewLabel("form"), w.Canvas())
	form.Show()
	w.Canvas().Unfocus()

	d.typedKeyHook(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if opened != 0 {
		t.Fatal("Return in an overlay above the picker must not confirm the picker")
	}
	d.typedRuneHook('b')
	if d.searchEntry.Text != "" {
		t.Fatalf("typing in an overlay above the picker must not search, got %q", d.searchEntry.Text)
	}

	// Once the overlay is gone the hooks work again.
	form.Hide()
	w.Canvas().Unfocus()
	d.typedKeyHook(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if opened != 1 {
		t.Fatalf("Return should confirm once the picker is on top, opened %d times", opened)
	}
}

func TestSaveDialog_ReturnInReplaceConfirmDoesNotStack(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "existing.txt")

	d := NewFileSave(func(fyne.URIWriteCloser, error) {}, w).(*fileDialog)
	showDialogAt(t, d, root)
	d.saveName.SetText("existing.txt")

	d.handleSaveTapped()
	overlays := len(w.Canvas().Overlays().List())
	if overlays < 2 {
		t.Fatalf("expected the Replace confirm above the picker, got %d overlays", overlays)
	}

	w.Canvas().Unfocus()
	d.typedKeyHook(&fyne.KeyEvent{Name: fyne.KeyReturn})
	// Return goes to the confirm's own safe choice (Cancel), never to Save
	// underneath it.
	if got := len(w.Canvas().Overlays().List()); got > overlays {
		t.Fatalf("Return while the confirm is on top stacked another overlay: %d -> %d", overlays, got)
	}
}

func TestShowMenu_IsKeyboardNavigable(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt")

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)

	var ran []string
	menu := fyne.NewMenu("",
		fyne.NewMenuItem("First", func() { ran = append(ran, "First") }),
		fyne.NewMenuItem("Second", func() { ran = append(ran, "Second") }),
	)
	d.ShowMenu(menu, fyne.NewPos(10, 10), d.fileList.content)

	m := d.activeMenu
	if m == nil {
		t.Fatal("expected an active menu")
	}
	if got := w.Canvas().Focused(); got != fyne.Focusable(m) {
		t.Fatalf("the menu should take keyboard focus, got %T", got)
	}

	m.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	m.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	m.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if len(ran) != 1 || ran[0] != "Second" {
		t.Fatalf("Down, Down, Return should run the second item, ran %v", ran)
	}
	if d.activeMenu != nil {
		t.Fatal("running an item should dismiss the menu")
	}

	// Escape dismisses without running anything, and the file view (which
	// had no focus before, as after a toolbar button tap) gets the keyboard.
	w.Canvas().Unfocus()
	d.ShowMenu(menu, fyne.NewPos(10, 10), d.fileList.content)
	d.activeMenu.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if d.activeMenu != nil || len(ran) != 1 {
		t.Fatalf("Escape should only dismiss, activeMenu=%v ran=%v", d.activeMenu, ran)
	}
	if got := w.Canvas().Focused(); got != fyne.Focusable(d.fileList.grid) {
		t.Fatalf("dismissing a menu with nothing focused should focus the file view, got %T", got)
	}

	// DismissMenu is idempotent.
	d.DismissMenu()
	d.DismissMenu()
}

func TestFileList_EscapeClearingSearchDoesNotSelect(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "alpha.txt", "beta.txt", "gamma.txt", "delta.txt")

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.view = ListView
	showDialogAt(t, d, root)

	d.searchEntry.SetText("ta") // beta, delta
	d.fileList.focusActiveView(w.Canvas())
	d.fileList.setKeyboardHighlight(1)

	// Escape clears the search, which rebuilds the listing and moves the
	// cursor back to the top. That reset must not register as navigation.
	d.fileList.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if d.searchEntry.Text != "" {
		t.Fatalf("Escape should clear the search, got %q", d.searchEntry.Text)
	}
	if len(d.selected) != 0 {
		t.Fatalf("clearing the search must not select anything, got %d selected", len(d.selected))
	}
}

func TestFileList_ArrowInEmptyGridDoesNotPanic(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "empty/", "full/a.txt")

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.view = GridView
	showDialogAt(t, d, filepath.Join(root, "empty"))

	// A sidebar pick focuses the grid, so arrows can arrive in an empty folder.
	// refyne's GridWrap would park its cursor on -1 and render item -1.
	d.fileList.focusActiveView(w.Canvas())
	for _, key := range []fyne.KeyName{fyne.KeyDown, fyne.KeyRight, fyne.KeyUp, fyne.KeyLeft} {
		d.fileList.grid.TypedKey(&fyne.KeyEvent{Name: key})
	}
	if len(d.selected) != 0 {
		t.Fatalf("arrows in an empty folder must not select anything, got %d", len(d.selected))
	}

	// The cursor is intact for the next folder: its first arrow selects item 0.
	d.SetLocation(listerFor(t, filepath.Join(root, "full")))
	d.fileList.focusActiveView(w.Canvas())
	d.fileList.grid.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	if got := selectedIndices(d); !equalInts(got, []int{0}) {
		t.Fatalf("first arrow in the next folder should select item 0, got %v", got)
	}
}
