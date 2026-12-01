package dialog

import (
	"fmt"
	"image"
	"image/color"
	"testing"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// shownDialog shows a multi-select dialog in view over a folder of n files
// named 00.txt, 01.txt, ... and returns it with its cells rendered.
func shownDialog(t *testing.T, view ViewLayout, multi bool, n int) *fileDialog {
	t.Helper()
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("%02d.txt", i)
	}
	root := makeTree(t, names...)
	w := newTestWindow(t)
	d := NewFileOpen(closeReaders, w, multi).(*fileDialog)
	d.view = view
	showDialogAt(t, d, root)
	if len(visibleCells(d)) == 0 {
		t.Fatal("test setup: no cells rendered")
	}
	return d
}

// visibleCells maps item ids to the cells currently showing them in the
// active view.
func visibleCells(d *fileDialog) map[int]*fileItem {
	cells := make(map[int]*fileItem)
	fl := d.fileList
	for item := range fl.live {
		if item.uri != nil && item.currentView == fl.view && item.id < len(fl.filtered) &&
			fl.filtered[item.id].String() == item.uri.String() && item.Visible() {
			cells[item.id] = item
		}
	}
	return cells
}

func visuals(d *fileDialog) map[int]itemVisual {
	out := make(map[int]itemVisual)
	for id, c := range visibleCells(d) {
		out[id] = c.visual
	}
	return out
}

func TestSelectionRepaint_OnlyTouchesChangedCells(t *testing.T) {
	for _, view := range []ViewLayout{ListView, GridView} {
		d := shownDialog(t, view, true, 12)
		fl := d.fileList

		// Count UpdateItem calls: a selection change must not rebind cells.
		updates := 0
		if view == GridView {
			orig := fl.grid.UpdateItem
			fl.grid.UpdateItem = func(id widget.GridWrapItemID, o fyne.CanvasObject) { updates++; orig(id, o) }
		} else {
			orig := fl.list.UpdateItem
			fl.list.UpdateItem = func(id widget.ListItemID, o fyne.CanvasObject) { updates++; orig(id, o) }
		}

		d.Select(2)
		before := visuals(d)
		d.Select(5)
		after := visuals(d)

		if updates != 0 {
			t.Errorf("view %v: selecting re-ran UpdateItem %d times", view, updates)
		}
		changed := 0
		for id, v := range after {
			if v != before[id] {
				changed++
			}
			if v.selected != (id == 5) {
				t.Errorf("view %v: cell %d selected=%v", view, id, v.selected)
			}
		}
		if changed != 2 {
			t.Errorf("view %v: %d cells changed, want 2 (old and new selection)", view, changed)
		}
	}
}

func TestListSelection_ContiguousRowsJoinIntoOneBlock(t *testing.T) {
	d := shownDialog(t, ListView, true, 8)
	d.SelectMultiple([]int{2, 3, 4})
	cells := visibleCells(d)

	want := map[int][2]bool{ // joinAbove, joinBelow
		1: {false, false}, 2: {false, true}, 3: {true, true}, 4: {true, false}, 5: {false, false},
	}
	for id, w := range want {
		v := cells[id].visual
		if v.joinAbove != w[0] || v.joinBelow != w[1] {
			t.Errorf("row %d joins above=%v below=%v, want %v", id, v.joinAbove, v.joinBelow, w)
		}
	}

	// The middle row reaches into both gaps with square corners; the ends
	// keep their outer corners round.
	half := theme.Padding() / 2
	mid, size := cells[3].bg, cells[3].Size()
	if mid.Position().Y != -half || mid.Size().Height != size.Height+2*half {
		t.Errorf("middle row bg at %v size %v, want it to cover the gaps around a %v row", mid.Position(), mid.Size(), size)
	}
	if mid.TopLeftCornerRadius != 0 || mid.BottomLeftCornerRadius != 0 || mid.CornerRadius != 0 {
		t.Errorf("middle row should have square corners: %+v", mid)
	}
	if top := cells[2].bg; top.TopLeftCornerRadius == 0 || top.BottomLeftCornerRadius != 0 {
		t.Errorf("first row should round its top corners only")
	}

	// Breaking the run splits the block.
	d.ToggleSelection(3)
	if v := visibleCells(d)[2].visual; v.joinBelow {
		t.Error("row 2 still joins a deselected row")
	}
}

func TestFocusRing_ShowsForKeyboardFocusOnly(t *testing.T) {
	d := shownDialog(t, ListView, true, 8)
	fl := d.fileList
	ring := func() []int {
		var ids []int
		for id, c := range visibleCells(d) {
			if c.visual.focused != c.focusRing.Visible() {
				t.Fatalf("cell %d: visual.focused=%v but ring visible=%v", id, c.visual.focused, c.focusRing.Visible())
			}
			if c.visual.focused {
				ids = append(ids, id)
			}
		}
		return ids
	}

	// A click focuses the view but shows no ring: the pointer was used.
	d.Select(1)
	d.focusFileList(1)
	if !fl.viewFocused {
		t.Fatal("test setup: the list should have focus")
	}
	if got := ring(); len(got) != 0 {
		t.Fatalf("ring after a click: %v", got)
	}

	// The keyboard brings it back, on the cursor item only, selected or not.
	fl.setKeyboardHighlight(2)
	fl.navigateFromKeyboard(2, fyne.KeyModifierShift)
	if got := ring(); len(got) != 1 || got[0] != 2 {
		t.Fatalf("ring after Shift+Down = %v, want [2]", got)
	}
	fl.setKeyboardHighlight(5)
	fl.navigateFromKeyboard(5, cursorModifier)
	if got := ring(); len(got) != 1 || got[0] != 5 || visibleCells(d)[5].visual.selected {
		t.Fatalf("ring after Ctrl+move = %v, want [5] on an unselected item", got)
	}

	// Focus leaving the view hides it; returning restores it.
	c := d.focusCanvas()
	d.focusSearch()
	if got := ring(); len(got) != 0 {
		t.Fatalf("ring with the search box focused: %v", got)
	}
	fl.focusActiveView(c)
	if got := ring(); len(got) != 1 {
		t.Fatalf("ring after refocusing: %v", got)
	}

	// A pointer click hides it again.
	click := &desktop.MouseEvent{Button: desktop.MouseButtonPrimary}
	visibleCells(d)[3].MouseUp(click)
	if got := ring(); len(got) != 0 {
		t.Fatalf("ring after a click: %v", got)
	}
}

func TestRefreshSelection_ForgetsDestroyedCells(t *testing.T) {
	d := shownDialog(t, ListView, true, 4)
	fl := d.fileList
	cell := visibleCells(d)[0]

	// refyne destroys the renderer of a cell it no longer uses (for example
	// one dropped from its pool); the list must not keep it alive.
	test.WidgetRenderer(cell).Destroy()
	if _, ok := fl.live[cell]; ok {
		t.Fatal("a destroyed cell is still tracked")
	}
	// Binding a cell again tracks it again.
	fl.refresh()
	if _, ok := fl.live[cell]; !ok {
		t.Fatal("a rebound cell is not tracked")
	}
}

func TestGridCheckBadge_MultiSelectOnly(t *testing.T) {
	multi := shownDialog(t, GridView, true, 6)
	multi.SelectMultiple([]int{1, 2})
	for id, c := range visibleCells(multi) {
		if want := id == 1 || id == 2; c.check.Visible() != want || c.checkMark.Visible() != want {
			t.Errorf("multi-select cell %d badge visible=%v, want %v", id, c.check.Visible(), want)
		}
	}

	single := shownDialog(t, GridView, false, 6)
	single.Select(1)
	if c := visibleCells(single)[1]; !c.bg.Visible() || c.check.Visible() {
		t.Errorf("single-select: selected=%v badge=%v, want a selection without a badge", c.bg.Visible(), c.check.Visible())
	}

	// The list never shows badges.
	list := shownDialog(t, ListView, true, 6)
	list.SelectMultiple([]int{1, 2})
	if c := visibleCells(list)[1]; c.check.Visible() {
		t.Error("list rows should not show a check badge")
	}
}

func TestFileItem_ThemeSwitchRecolours(t *testing.T) {
	a := test.NewTempApp(t)
	a.Settings().SetTheme(theme.LightTheme()) //nolint:staticcheck
	item := newFileItem(&mockPicker{}, nil, calculateItemSizeWithZoom)
	test.WidgetRenderer(item)
	item.setVisual(itemVisual{selected: true})
	lightFrame := item.thumbFrame.StrokeColor

	a.Settings().SetTheme(theme.DarkTheme()) //nolint:staticcheck
	item.Refresh()
	if item.bg.FillColor != theme.Color(theme.ColorNameSelection) {
		t.Fatalf("selection colour not re-read: %v", item.bg.FillColor)
	}
	if item.focusRing.StrokeColor != theme.Color(theme.ColorNamePrimary) {
		t.Fatal("focus ring colour not re-read")
	}
	if f := item.thumbFrame.StrokeColor; f != theme.Color(theme.ColorNameSeparator) || f == lightFrame {
		t.Fatalf("thumbnail frame not recoloured for the dark theme: %v", f)
	}
}

func TestListRowHeight_FitsIconAndText(t *testing.T) {
	test.NewTempApp(t)
	pad := theme.Padding()
	for _, z := range zoomLevels {
		h := calculateItemSizeWithZoom(ListView, z).Height
		if h < textLineHeight()+2*pad || h < fileInlineIconSize*z+2*pad {
			t.Errorf("zoom %v: row height %v leaves no padding around the icon or text", z, h)
		}
	}
	// Grid cells fit the icon and a two-line label.
	if h := calculateItemSizeWithZoom(GridView, 1).Height; h < fileIconSize+widget.NewLabel("A\nA").MinSize().Height {
		t.Errorf("grid cell height %v cannot fit the icon and two lines", h)
	}
}

func TestListHeader_ClickSortsAndFlips(t *testing.T) {
	d := shownDialog(t, ListView, true, 3)
	h := d.listHeader
	if !h.Visible() {
		t.Fatal("the header should show in list view")
	}
	name, modified, size := h.cells[0], h.cells[1], h.cells[2]

	test.Tap(modified)
	if d.sortOrder != SortDateDesc {
		t.Fatalf("first click on Modified = %v, want newest first", d.sortOrder)
	}
	test.Tap(modified)
	if d.sortOrder != SortDateAsc {
		t.Fatalf("second click on Modified = %v, want oldest first", d.sortOrder)
	}
	test.Tap(size)
	if d.sortOrder != SortSizeDesc {
		t.Fatalf("click on Size = %v, want largest first", d.sortOrder)
	}
	test.Tap(name)
	if d.sortOrder != SortNameAsc || d.fileList.sortOrder != SortNameAsc {
		t.Fatalf("click on Name = %v, want A to Z", d.sortOrder)
	}
	// A real click unfocuses whatever had focus (header cells cannot take
	// it); the listing gets it back so the arrow keys keep working.
	d.focusCanvas().Unfocus()
	test.Tap(name)
	if got := d.focusCanvas().Focused(); got != d.fileList.list {
		t.Fatalf("focus after a header click = %T, want the list", got)
	}

	// Only the active column shows an arrow.
	for _, c := range h.cells {
		arrow := test.WidgetRenderer(c).(*headerCellRenderer).arrow
		if arrow.Visible() != (c == name) {
			t.Errorf("%s arrow visible=%v", c.title, arrow.Visible())
		}
	}

	// The header follows other sort controls and hides in grid view.
	d.setSortOrder(sortByKind, false)
	if on, asc := h.cells[3].active(); !on || asc {
		t.Error("the Kind column should show the descending kind order")
	}
	d.SetView(GridView)
	if h.Visible() {
		t.Error("the header should hide in grid view")
	}
}

func TestListHeader_AlignsWithRowColumns(t *testing.T) {
	d := shownDialog(t, ListView, true, 3)
	d.win.Resize(fyne.NewSize(1100, 700))
	fyne.DoAndWait(func() {})
	cell := visibleCells(d)[0]
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	cols := listColumns(cell.Size().Width)
	if !cols.showKind {
		t.Fatalf("test setup: expected every column at this width, got %+v", cols)
	}

	for n, hc := range d.listHeader.cells[1:] {
		meta := cell.meta[n]
		if !meta.Visible() {
			t.Fatalf("column %s not shown in the row", hc.title)
		}
		titleX := abs(hc).X + hc.textInset
		valueX := abs(meta).X
		if hc.trailing {
			// Right-aligned: compare the right edges.
			titleX = abs(hc).X + hc.Size().Width - hc.textInset
			valueX += meta.Size().Width
		}
		if d := titleX - valueX; d < -0.5 || d > 0.5 {
			t.Errorf("%s title at %v, values at %v", hc.title, titleX, valueX)
		}
	}
	// Name lines up with the row icons.
	name := d.listHeader.cells[0]
	if d := abs(name).X + name.textInset - abs(cell.customIcon).X; d < -0.5 || d > 0.5 {
		t.Errorf("Name title is %v off the icons", d)
	}
}

func TestUnreadableFolder_IsDimmedAfterFailedOpen(t *testing.T) {
	root, _ := lockedTree(t, "a.txt")
	w := newTestWindow(t)
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.view = ListView
	showDialogAt(t, d, root)

	id := indexOfName(d, "locked")
	cell := visibleCells(d)[id]
	if cell.look != lookNormal {
		t.Fatalf("test setup: folder dimmed before opening it")
	}
	d.navigateToEntry(d.fileList.entry(d.fileList.filtered[id]))

	cell = visibleCells(d)[id]
	if cell.look != lookUnusable || cell.label.Importance != widget.LowImportance {
		t.Fatalf("an unreadable folder should be drawn subdued: look=%v importance=%v", cell.look, cell.label.Importance)
	}
	if res, ok := cell.customIcon.Resource.(*theme.DisabledResource); !ok || res == nil {
		t.Fatalf("an unreadable folder should get a disabled icon, got %T", cell.customIcon.Resource)
	}
}

func TestThumbnailFrame_OnlyForOpaquePictures(t *testing.T) {
	test.NewTempApp(t)
	item := newFileItem(&mockPicker{}, nil, calculateItemSizeWithZoom)
	test.WidgetRenderer(item)
	item.Resize(calculateItemSizeWithZoom(GridView, 1))

	item.showThumbnail(canvasImage(true))
	if !item.thumbFrame.Visible() || item.thumbFrame.Size() != item.thumbnail.Size() || item.thumbFrame.Position() != item.thumbnail.Position() {
		t.Fatalf("an opaque thumbnail should be framed exactly: frame %v@%v image %v@%v",
			item.thumbFrame.Size(), item.thumbFrame.Position(), item.thumbnail.Size(), item.thumbnail.Position())
	}
	if item.thumbnail.CornerRadius != theme.InputRadiusSize() {
		t.Fatal("thumbnails should have rounded corners")
	}
	item.showThumbnail(canvasImage(false))
	if item.thumbFrame.Visible() {
		t.Fatal("a transparent thumbnail should not be framed")
	}
}

// canvasImage is a 40x30 picture, fully opaque or with a transparent corner.
func canvasImage(opaque bool) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for y := range 30 {
		for x := range 40 {
			img.SetNRGBA(x, y, color.NRGBA{R: 200, G: 120, B: 60, A: 255})
		}
	}
	if !opaque {
		img.SetNRGBA(0, 0, color.NRGBA{})
	}
	return img
}

// Ctrl-click toggles an item in and out of the selection. On macOS the
// driver reports Cmd on mouse events as Control (and turns Control-click
// into a secondary click), so the same check serves Cmd-click there.
func TestCtrlClick_TogglesSelection(t *testing.T) {
	d := shownDialog(t, ListView, true, 4)
	cells := visibleCells(d)
	cells[0].MouseUp(&desktop.MouseEvent{Button: desktop.MouseButtonPrimary})
	ctrl := &desktop.MouseEvent{Button: desktop.MouseButtonPrimary, Modifier: fyne.KeyModifierControl}
	cells[2].MouseUp(ctrl)
	if len(d.selected) != 2 {
		t.Fatalf("Ctrl-click should add to the selection, got %d selected", len(d.selected))
	}
	cells[0].MouseUp(ctrl)
	if len(d.selected) != 1 || d.selected[d.fileList.filtered[2].String()] == nil {
		t.Fatalf("a second Ctrl-click should remove the item, got %v", d.selected)
	}
	if d.activeMenu != nil {
		t.Fatal("a Ctrl-click must not open the context menu")
	}
}

// The thin gap under a list row belongs to the list; a click there acts on
// the row, as a right-click there already does.
func TestListRowGapClick_SelectsTheRow(t *testing.T) {
	d := shownDialog(t, ListView, true, 4)
	fl := d.fileList
	d.Select(2)
	step := fl.itemSizeWithZoom(ListView, fl.getZoom()).Height
	fl.list.onTapped(fyne.NewPos(10, step+1)) // just below row 0
	if got := d.selectionInOrder(); len(got) != 1 || got[0].String() != fl.filtered[0].String() {
		t.Fatalf("a click in row 0's gap should select it, got %v", got)
	}
}

// A marquee drawn with Ctrl/Cmd or Shift held adds to the selection; a
// plain one replaces it.
func TestMarqueeWithModifier_AddsToSelection(t *testing.T) {
	d := shownDialog(t, ListView, true, 6)
	fl := d.fileList
	step := fl.itemSizeWithZoom(ListView, fl.getZoom()).Height
	marquee := func() {
		fl.onSelectionDrag(fyne.NewPos(10, 2), fyne.NewPos(60, step*1.5+4)) // rows 0 and 1
		fl.onSelectionEnd()
	}

	d.Select(5)
	withModifiers(t, fyne.KeyModifierShortcutDefault)
	marquee()
	if len(d.selected) != 3 || !d.IsSelected(fl.filtered[5]) || !d.IsSelected(fl.filtered[0]) || !d.IsSelected(fl.filtered[1]) {
		t.Fatalf("a Ctrl-drag should add rows 0 and 1 to row 5, got %v", d.selected)
	}

	withModifiers(t, 0)
	d.Select(5)
	marquee()
	if len(d.selected) != 2 || d.IsSelected(fl.filtered[5]) {
		t.Fatalf("a plain drag should replace the selection, got %v", d.selected)
	}
}
