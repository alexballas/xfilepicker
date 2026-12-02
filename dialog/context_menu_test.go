package dialog

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/driver/desktop"
)

// cellNamed returns the rendered cell showing name in the active view.
func cellNamed(t *testing.T, d *fileDialog, name string) *fileItem {
	t.Helper()
	id := indexOfName(d, name)
	if c := visibleCells(d)[id]; id >= 0 && c != nil {
		return c
	}
	t.Fatalf("%s is not rendered", name)
	return nil
}

func menuLabels(m *fyne.Menu) []string {
	var out []string
	for _, item := range m.Items {
		if !item.IsSeparator {
			out = append(out, item.Label)
		}
	}
	return out
}

// rightClick right-clicks the cell showing name and returns the menu the
// dialog opened for it.
func rightClick(t *testing.T, d *fileDialog, name string) *fyne.Menu {
	t.Helper()
	cell := cellNamed(t, d, name)
	cell.TappedSecondary(&fyne.PointEvent{Position: fyne.NewPos(5, 5)})
	if d.activeMenu == nil {
		t.Fatalf("right-clicking %s opened no menu", name)
	}
	return d.itemMenu(cell.entry)
}

// The plan's acceptance: right-click works in single, save and folder modes.
func TestItemMenu_InEveryMode(t *testing.T) {
	t.Run("open a file", func(t *testing.T) {
		d, _ := openTreeDialog(t, openDialogModeFile, "docs/", "a.txt", "b.txt")
		var opened []string
		d.callback = func(r []fyne.URIReadCloser, err error) {
			for _, rc := range r {
				opened = append(opened, rc.URI().Name())
				_ = rc.Close()
			}
		}
		menu := rightClick(t, d, "b.txt")
		if got := strings.Join(menuLabels(menu), ", "); got != "Open, Copy Path, Copy Name" {
			t.Fatalf("file menu = %s", got)
		}
		if got := d.selectionInOrder(); len(got) != 1 || got[0].Name() != "b.txt" {
			t.Fatalf("right-click should select the item, got %v", got)
		}
		d.DismissMenu() // as PopUpMenu does before it runs an item
		if d.focusCanvas().Focused() != activeView(d) {
			t.Fatal("the files should have the keyboard once the menu closes")
		}
		runMenuItem(t, menu, "Open")
		if len(opened) != 1 || opened[0] != "b.txt" {
			t.Fatalf("Open should open b.txt, got %v", opened)
		}
	})

	t.Run("open a folder", func(t *testing.T) {
		d, root := openTreeDialog(t, openDialogModeFile, "docs/", "a.txt")
		runMenuItem(t, rightClick(t, d, "docs"), "Open Folder")
		if d.dir.Path() != filepath.ToSlash(filepath.Join(root, "docs")) {
			t.Fatalf("Open Folder should enter it, at %s", d.dir.Path())
		}
	})

	t.Run("folder mode", func(t *testing.T) {
		d, root := openTreeDialog(t, openDialogModeFolder, "docs/", "music/")
		var chosen fyne.ListableURI
		d.folderCallback = func(l fyne.ListableURI, err error) { chosen = l }
		menu := rightClick(t, d, "docs")
		if got := strings.Join(menuLabels(menu), ", "); got != "Open Folder, Choose “docs”, Copy Path, Copy Name" {
			t.Fatalf("folder mode menu = %s", got)
		}
		runMenuItem(t, menu, "Choose “docs”")
		if chosen == nil || chosen.Path() != filepath.ToSlash(filepath.Join(root, "docs")) || d.shown {
			t.Fatalf("Choose should return the folder and close, got %v", chosen)
		}
	})

	t.Run("save mode", func(t *testing.T) {
		d, _ := openTreeDialog(t, openDialogModeSave, "a.txt", "b.txt")
		d.saveName.SetText("mine.txt")
		menu := rightClick(t, d, "a.txt")
		if d.saveName.Text != "mine.txt" {
			t.Fatalf("a right-click must not rename the file being saved, got %q", d.saveName.Text)
		}
		if got := strings.Join(menuLabels(menu), ", "); got != "Use This Name, Copy Path, Copy Name" {
			t.Fatalf("save menu = %s", got)
		}
		d.DismissMenu()
		runMenuItem(t, menu, "Use This Name")
		if d.saveName.Text != "a.txt" || d.focusCanvas().Focused() != d.saveName {
			t.Fatalf("Use This Name should take the name and focus the field, got %q", d.saveName.Text)
		}
	})
}

func TestItemMenu_ActsOnTheSelectionItBelongsTo(t *testing.T) {
	d := shownDialog(t, GridView, true, 5)
	d.SelectMultiple([]int{1, 2, 3})

	menu := rightClick(t, d, "02.txt")
	if got := len(d.selected); got != 3 {
		t.Fatalf("right-clicking a selected item keeps the selection, got %d", got)
	}
	if got := strings.Join(menuLabels(menu), ", "); got != "Open, Deselect, Copy 3 Paths, Copy 3 Names" {
		t.Fatalf("group menu = %s", got)
	}
	runMenuItem(t, menu, "Copy 3 Names")
	if got := fyne.CurrentApp().Clipboard().Content(); got != strings.Join([]string{"01.txt", "02.txt", "03.txt"}, lineBreak(runtime.GOOS)) {
		t.Fatalf("names copied = %q", got)
	}
	runMenuItem(t, menu, "Deselect")
	if !equalInts(selectedIndices(d), []int{1, 3}) {
		t.Fatalf("Deselect should drop only the item, got %v", selectedIndices(d))
	}

	rightClick(t, d, "04.txt")
	if !equalInts(selectedIndices(d), []int{4}) {
		t.Fatalf("right-clicking another item selects it alone, got %v", selectedIndices(d))
	}
}

// The menu's Open follows the confirm button. P8 changed what that does with
// a mixed selection: it opens the files and leaves the folders out (it used
// to be disabled); a selection of folders only still cannot be opened.
func TestItemMenu_OpenFollowsTheConfirmButton(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "docs/", "more/", "a.txt")
	d.allowMultiple = true
	var opened []string
	d.callback = func(r []fyne.URIReadCloser, err error) {
		for _, rc := range r {
			opened = append(opened, rc.URI().Name())
			_ = rc.Close()
		}
	}

	d.SelectMultiple([]int{0, 1})
	if item := findMenuItem(rightClick(t, d, "docs"), "Open"); item != nil {
		t.Fatal("a folder's menu offers Open Folder, not Open")
	}
	if !d.open.Disabled() {
		t.Fatal("folders alone cannot be opened as files")
	}

	d.SelectAll()
	item := findMenuItem(rightClick(t, d, "a.txt"), "Open")
	if item == nil || item.Disabled {
		t.Fatal("Open should open the files of a mixed selection")
	}
	item.Action()
	if strings.Join(opened, ",") != "a.txt" {
		t.Fatalf("only the file should be opened, got %v", opened)
	}
}

// Empty space: a click deselects and keeps the keyboard in the files; a
// right-click opens the folder's menu.
func TestBackgroundClicks(t *testing.T) {
	d := shownDialog(t, ListView, true, 3)
	c := d.focusCanvas()
	d.SelectMultiple([]int{0, 1})
	c.Unfocus()

	// The thin gap between two rows belongs to the list widget, but a click
	// there is a click on the row, not beside the items.
	rowH := d.fileList.getItemSize().Height
	d.fileList.list.Tapped(&fyne.PointEvent{Position: fyne.NewPos(20, rowH+1)})
	if got := d.selectionInOrder(); len(got) != 1 || got[0].String() != d.fileList.filtered[0].String() {
		t.Fatalf("a click in the gap below row 0 should select row 0, got %v", got)
	}
	d.SelectMultiple([]int{0, 1})
	d.fileList.list.TappedSecondary(&fyne.PointEvent{Position: fyne.NewPos(20, rowH+1)})
	if d.activeMenu == nil || len(d.selected) != 2 {
		t.Fatal("a right-click in the gap below a selected row opens that row's menu")
	}
	d.DismissMenu()

	d.fileList.list.Tapped(&fyne.PointEvent{Position: fyne.NewPos(20, 300)})
	if len(d.selected) != 0 || c.Focused() != d.fileList.list {
		t.Fatal("a click beside the items should deselect them and focus the list")
	}

	d.Select(2)
	d.fileList.list.TappedSecondary(&fyne.PointEvent{Position: fyne.NewPos(20, 300)})
	if d.activeMenu == nil || len(d.selected) != 0 {
		t.Fatal("a right-click beside the items should open the folder menu and deselect")
	}
	menu := d.backgroundMenu()
	want := "New Folder…, Refresh, Sort By, View, Show Hidden Files, Select All, Copy Location"
	if got := strings.Join(menuLabels(menu), ", "); got != want {
		t.Fatalf("background menu = %s", got)
	}
	if findMenuItem(menu, "Sort By").ChildMenu == nil || findMenuItem(menu, "View").ChildMenu == nil {
		t.Fatal("Sort By and View should be submenus")
	}
	if findMenuItem(menu, "Refresh").Shortcut == nil {
		t.Fatal("menu items should show their shortcuts")
	}
	runMenuItem(t, findMenuItem(menu, "View").ChildMenu, "Grid")
	if d.view != GridView {
		t.Fatal("View ▸ Grid should switch views")
	}
	runMenuItem(t, menu, "Copy Location")
	if got := fyne.CurrentApp().Clipboard().Content(); got != filepath.FromSlash(d.dir.Path()) {
		t.Fatalf("Copy Location copied %q", got)
	}

	f, root := openTreeDialog(t, openDialogModeFolder, "a/")
	if got := menuLabels(f.backgroundMenu())[0]; got != "Choose “"+filepath.Base(root)+"”" {
		t.Fatalf("a folder dialog's background menu should start with choosing the folder, got %s", got)
	}
}

// The plan's acceptance: Shift+F10 opens the menu at the focused item.
func TestContextMenuKey(t *testing.T) {
	d := shownDialog(t, GridView, false, 4)
	d.focusFileList(2)
	withModifiers(t, fyne.KeyModifierShift)
	d.fileList.grid.TypedKey(key(fyne.KeyF10))
	if d.activeMenu == nil || !equalInts(selectedIndices(d), []int{2}) {
		t.Fatalf("Shift+F10 should open the menu of the cursor item, selecting it: %v", selectedIndices(d))
	}
	if !visibleCells(d)[2].visual.focused {
		t.Fatal("the keyboard opened it, so the focus ring shows")
	}
	pos, size := d.fileList.cellRect(2)
	drv := fyne.CurrentApp().Driver()
	cell := visibleCells(d)[2]
	at := drv.AbsolutePositionForObject(cell).Subtract(drv.AbsolutePositionForObject(d.fileList.grid))
	if at != pos || cell.Size() != size {
		t.Fatalf("cellRect(2) = %v %v, the cell is at %v %v", pos, size, at, cell.Size())
	}

	d.DismissMenu()
	withModifiers(t, 0)
	d.fileList.grid.TypedKey(key(desktop.KeyMenu))
	if d.activeMenu == nil {
		t.Fatal("the Menu key should open it too")
	}

	e, _ := openTreeDialog(t, openDialogModeFile)
	e.fileList.list.TypedKey(key(desktop.KeyMenu))
	if e.activeMenu == nil {
		t.Fatal("in an empty folder the Menu key opens the folder menu")
	}
}

// The plan's acceptance: a 3px jitter during a click in multi mode still
// selects (no marquee), and a double-click with a wobble still opens.
func TestMarqueeDeadZone(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "docs/", "a.txt", "b.txt")
	d.allowMultiple = true
	d.fileList.refresh() // multi-select wraps the view in the marquee overlay
	ov := d.fileList.overlay
	wobble := func() {
		ov.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(32, 12)}, Dragged: fyne.Delta{DX: 2, DY: 2}})
		ov.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(33, 13)}, Dragged: fyne.Delta{DX: 1, DY: 1}})
	}
	click := &desktop.MouseEvent{Button: desktop.MouseButtonPrimary}

	b := cellNamed(t, d, "b.txt")
	wobble()
	if d.fileList.dragSelecting || ov.rect.Visible() {
		t.Fatal("a 3px wobble must not start a marquee")
	}
	b.MouseUp(click) // refyne delivers MouseUp before DragEnd
	ov.DragEnd()
	if got := d.selectionInOrder(); len(got) != 1 || got[0].Name() != "b.txt" {
		t.Fatalf("the shaky click should select b.txt, got %v", got)
	}
	if !d.fileList.lastDragTime.IsZero() {
		t.Fatal("a click must not arm the after-drag click guard")
	}

	docs := cellNamed(t, d, "docs")
	docs.MouseUp(click)
	wobble()
	docs.MouseUp(click)
	ov.DragEnd()
	if d.dir.Path() != filepath.ToSlash(filepath.Join(root, "docs")) {
		t.Fatalf("a double-click with a wobble should open the folder, at %s", d.dir.Path())
	}

	// A real drag past the threshold still draws a marquee.
	ov.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(40, 40)}, Dragged: fyne.Delta{DX: 10, DY: 30}})
	if !ov.rect.Visible() {
		t.Fatal("a drag past the threshold should draw the marquee")
	}
	ov.DragEnd()
}

// A click on the empty space that wobbles enough for refyne to start a drag
// (so no Tapped follows) still clears the selection and takes the keyboard.
func TestMarqueeDeadZone_ShakyBackgroundClick(t *testing.T) {
	for _, v := range []ViewLayout{GridView, ListView} {
		d, _ := openTreeDialog(t, openDialogModeFile, "a.txt", "b.txt")
		d.allowMultiple = true
		d.SetView(v)
		d.fileList.refresh()
		d.Select(indexOfName(d, "a.txt"))
		d.focusCanvas().Unfocus()
		ov := d.fileList.overlay
		ov.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(42, 402)}, Dragged: fyne.Delta{DX: 2, DY: 2}})
		ov.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(43, 403)}, Dragged: fyne.Delta{DX: 1, DY: 1}})
		ov.DragEnd()
		if len(d.selected) != 0 {
			t.Fatalf("view %v: a shaky click on the background should deselect, got %v", v, d.selected)
		}
		if d.focusCanvas().Focused() != activeView(d) {
			t.Fatalf("view %v: the click should focus the view, got %T", v, d.focusCanvas().Focused())
		}
	}
}
