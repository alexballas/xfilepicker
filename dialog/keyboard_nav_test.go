package dialog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
)

// newKeyboardNavDialog builds a multi-select file dialog populated with the
// given file names and pointed at a fresh temp directory. It deliberately avoids
// makeUI so the test exercises selection logic without constructing the full
// toolbar (which is irrelevant here).
func newKeyboardNavDialog(t *testing.T, names ...string) *fileDialog {
	t.Helper()

	a := test.NewApp()
	t.Cleanup(a.Quit)

	w := a.NewWindow("Test")
	root := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s failed: %v", name, err)
		}
	}

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	d.fileList = newFileList(d)
	d.fileList.setView(ListView)

	lister, err := storage.ListerForURI(storage.NewFileURI(root))
	if err != nil {
		t.Fatalf("lister failed: %v", err)
	}
	d.refreshDir(lister)

	if len(d.fileList.filtered) != len(names) {
		t.Fatalf("expected %d files, got %d", len(names), len(d.fileList.filtered))
	}
	return d
}

// selectedIndices reports which filtered items are currently selected, in order.
func selectedIndices(d *fileDialog) []int {
	var ids []int
	for i, u := range d.fileList.filtered {
		if d.IsSelected(u) {
			ids = append(ids, i)
		}
	}
	return ids
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFileList_KeyboardArrow_SelectsLikeClick(t *testing.T) {
	d := newKeyboardNavDialog(t, "a.txt", "b.txt", "c.txt", "d.txt")

	d.Select(0)

	// A plain arrow must replace the selection with the newly focused item,
	// exactly as a single click does.
	d.fileList.navigateFromKeyboard(2, 0)

	if got := selectedIndices(d); !equalInts(got, []int{2}) {
		t.Fatalf("plain arrow should select only the focused item, got %v", got)
	}
	if got := d.anchorIndex(); got != 2 {
		t.Fatalf("plain arrow should move the anchor to the focused item, got %d", got)
	}
}

func TestFileList_KeyboardShiftArrow_ExtendsRangeFromAnchor(t *testing.T) {
	d := newKeyboardNavDialog(t, "a.txt", "b.txt", "c.txt", "d.txt", "e.txt")

	d.Select(1) // anchor is now 1

	// Shift+arrow extends from the anchor to the focused item.
	d.fileList.navigateFromKeyboard(3, fyne.KeyModifierShift)
	if got := selectedIndices(d); !equalInts(got, []int{1, 2, 3}) {
		t.Fatalf("shift extend should select range 1..3, got %v", got)
	}
	if got := d.anchorIndex(); got != 1 {
		t.Fatalf("shift extend must not move the anchor, got %d", got)
	}

	// Extending further grows the range.
	d.fileList.navigateFromKeyboard(4, fyne.KeyModifierShift)
	if got := selectedIndices(d); !equalInts(got, []int{1, 2, 3, 4}) {
		t.Fatalf("shift extend should grow range to 1..4, got %v", got)
	}

	// Moving back toward the anchor shrinks the range rather than leaving stale
	// items selected.
	d.fileList.navigateFromKeyboard(2, fyne.KeyModifierShift)
	if got := selectedIndices(d); !equalInts(got, []int{1, 2}) {
		t.Fatalf("shift back toward anchor should shrink range to 1..2, got %v", got)
	}
}

func TestFileList_KeyboardCtrlArrow_MovesFocusWithoutSelecting(t *testing.T) {
	d := newKeyboardNavDialog(t, "a.txt", "b.txt", "c.txt", "d.txt")

	d.Select(1)

	// Ctrl+arrow moves the focus cursor only; the selection and anchor are left
	// untouched.
	d.fileList.navigateFromKeyboard(3, cursorModifier)

	if got := selectedIndices(d); !equalInts(got, []int{1}) {
		t.Fatalf("ctrl move must keep the existing selection, got %v", got)
	}
	if got := d.anchorIndex(); got != 1 {
		t.Fatalf("ctrl move must not change the anchor, got %d", got)
	}
}

func TestFileList_ArrowKeyNavigationIsWired(t *testing.T) {
	d := newKeyboardNavDialog(t, "a.txt", "b.txt", "c.txt")

	if d.fileList.list.OnKeyboardNavigated == nil {
		t.Fatal("list keyboard navigation callback is not wired")
	}
	if d.fileList.grid.OnKeyboardNavigated == nil {
		t.Fatal("grid keyboard navigation callback is not wired")
	}

	// Driving the real widget TypedKey path (the test driver reports no
	// modifiers, so this is the plain-arrow case). The cursor starts on item 0
	// of a fresh folder. P1 deliberately changed the first arrow: with nothing
	// selected it selects the item under the cursor instead of skipping past it
	// (it used to select item 1 here). Later arrows move and select as before.
	d.fileList.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	if got := selectedIndices(d); !equalInts(got, []int{0}) {
		t.Fatalf("first arrow with nothing selected should select the cursor item, got %v", got)
	}

	d.fileList.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	if got := selectedIndices(d); !equalInts(got, []int{1}) {
		t.Fatalf("arrow key navigation should select the newly focused item, got %v", got)
	}
}

func TestFileList_PageDown_SelectsVisiblePageTarget(t *testing.T) {
	d := newKeyboardNavDialog(t,
		"00.txt", "01.txt", "02.txt", "03.txt", "04.txt",
		"05.txt", "06.txt", "07.txt", "08.txt", "09.txt",
	)
	d.fileList.list.Resize(fyne.NewSize(400, 100))

	d.Select(0)
	d.fileList.keyboardFocus = 0
	want := d.fileList.pageNavigationTarget(0, fyne.KeyPageDown)
	d.fileList.pageFromKeyboard(fyne.KeyPageDown, 0)

	if got := selectedIndices(d); !equalInts(got, []int{want}) {
		t.Fatalf("page down should select the last item in the visible page, got %v", got)
	}
	if d.fileList.keyboardFocus != want {
		t.Fatalf("page down should move keyboard focus to %d, got %d", want, d.fileList.keyboardFocus)
	}
}

func TestFileList_PageUp_SelectsVisiblePageTarget(t *testing.T) {
	d := newKeyboardNavDialog(t,
		"00.txt", "01.txt", "02.txt", "03.txt", "04.txt",
		"05.txt", "06.txt", "07.txt", "08.txt", "09.txt",
	)
	d.fileList.list.Resize(fyne.NewSize(400, 100))

	d.Select(6)
	d.fileList.keyboardFocus = 6
	want := d.fileList.pageNavigationTarget(6, fyne.KeyPageUp)
	d.fileList.pageFromKeyboard(fyne.KeyPageUp, 0)

	if got := selectedIndices(d); !equalInts(got, []int{want}) {
		t.Fatalf("page up should select the first item in the previous visible page, got %v", got)
	}
	if d.fileList.keyboardFocus != want {
		t.Fatalf("page up should move keyboard focus to %d, got %d", want, d.fileList.keyboardFocus)
	}
}

func TestFileList_ShiftPageDown_ExtendsRangeFromAnchor(t *testing.T) {
	d := newKeyboardNavDialog(t,
		"00.txt", "01.txt", "02.txt", "03.txt", "04.txt",
		"05.txt", "06.txt", "07.txt", "08.txt", "09.txt",
	)
	d.fileList.list.Resize(fyne.NewSize(400, 100))

	d.Select(1)
	d.fileList.keyboardFocus = 1
	want := d.fileList.pageNavigationTarget(1, fyne.KeyPageDown)
	d.fileList.pageFromKeyboard(fyne.KeyPageDown, fyne.KeyModifierShift)

	if got := selectedIndices(d); !equalInts(got, intRange(1, want)) {
		t.Fatalf("shift page down should extend the selection range, got %v", got)
	}
	if got := d.anchorIndex(); got != 1 {
		t.Fatalf("shift page down must not move the selection anchor, got %d", got)
	}
}

func TestFileList_CtrlPageDown_MovesFocusWithoutSelecting(t *testing.T) {
	d := newKeyboardNavDialog(t,
		"00.txt", "01.txt", "02.txt", "03.txt", "04.txt",
		"05.txt", "06.txt", "07.txt", "08.txt", "09.txt",
	)
	d.fileList.list.Resize(fyne.NewSize(400, 100))

	d.Select(1)
	d.fileList.keyboardFocus = 1
	want := d.fileList.pageNavigationTarget(1, fyne.KeyPageDown)
	d.fileList.pageFromKeyboard(fyne.KeyPageDown, cursorModifier)

	if got := selectedIndices(d); !equalInts(got, []int{1}) {
		t.Fatalf("ctrl page down must keep the existing selection, got %v", got)
	}
	if d.fileList.keyboardFocus != want {
		t.Fatalf("ctrl page down should move keyboard focus to %d, got %d", want, d.fileList.keyboardFocus)
	}
}

func TestFileList_GridPageDown_MovesByVisibleRowsAndColumns(t *testing.T) {
	d := newKeyboardNavDialog(t,
		"00.txt", "01.txt", "02.txt", "03.txt", "04.txt", "05.txt",
		"06.txt", "07.txt", "08.txt", "09.txt", "10.txt", "11.txt",
	)
	d.fileList.setView(GridView)
	d.fileList.grid.Resize(fyne.NewSize(360, 260))
	d.fileList.onResize()

	cols := d.fileList.grid.ColumnCount()
	if cols < 2 {
		t.Fatalf("test setup expected multiple grid columns, got %d", cols)
	}

	d.Select(1)
	d.fileList.keyboardFocus = 1
	d.fileList.pageFromKeyboard(fyne.KeyPageDown, 0)

	want := 1 + d.fileList.pageNavigationDelta()
	if got := selectedIndices(d); !equalInts(got, []int{want}) {
		t.Fatalf("grid page down should keep column and move one visible page row to %d, got %v", want, got)
	}
}

func TestFileList_PageDownKeyIsHandledByFocusedList(t *testing.T) {
	d := newKeyboardNavDialog(t,
		"00.txt", "01.txt", "02.txt", "03.txt", "04.txt",
		"05.txt", "06.txt", "07.txt", "08.txt", "09.txt",
	)
	d.fileList.list.Resize(fyne.NewSize(400, 100))

	d.Select(0)
	d.fileList.focusForKeyboardNav(d.parent.Canvas(), 0)
	want := d.fileList.pageNavigationTarget(0, fyne.KeyPageDown)
	d.fileList.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyPageDown})

	if got := selectedIndices(d); !equalInts(got, []int{want}) {
		t.Fatalf("focused list PageDown should select the page target, got %v", got)
	}
}

func TestFileDialog_SelectAllSelectsVisibleFilteredFiles(t *testing.T) {
	d := newKeyboardNavDialog(t, "apple.txt", "banana.txt", "pineapple.txt")

	d.fileList.setFilter("apple")
	d.SelectAll()

	if got := selectedIndices(d); !equalInts(got, []int{0, 1}) {
		t.Fatalf("select all should select the visible filtered items, got %v", got)
	}
	if len(d.selected) != 2 {
		t.Fatalf("select all should not include filtered-out files, got %d selected", len(d.selected))
	}
	if got := d.anchorIndex(); got != 1 {
		t.Fatalf("select all should place the selection anchor on the last visible item, got %d", got)
	}
}

func TestFileDialog_SelectAllIgnoredWhenSingleSelect(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	w := a.NewWindow("Test")
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s failed: %v", name, err)
		}
	}

	d := NewFileOpen(closeReaders, w, false).(*fileDialog)
	d.fileList = newFileList(d)
	d.fileList.setView(ListView)

	lister, err := storage.ListerForURI(storage.NewFileURI(root))
	if err != nil {
		t.Fatalf("lister failed: %v", err)
	}
	d.refreshDir(lister)
	d.SelectAll()

	if len(d.selected) != 0 {
		t.Fatalf("single-select dialog should ignore select all, got %d selected", len(d.selected))
	}
}

// TestFileDialog_SelectAllWithNothingFocused: P4 stopped registering Select
// All on the host's canvas (RemoveShortcut on Hide would delete a host
// app's own Ctrl+A). With nothing focused (a click on a scroll bar), the
// key-down hook hands the keyboard to the view first, so the shortcut that
// follows reaches the view's TypedShortcut.
func TestFileDialog_SelectAllWithNothingFocused(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt", "b.txt", "c.txt")
	d.allowMultiple = true
	c := d.focusCanvas()
	c.Unfocus()

	d.keyDownHook(&fyne.KeyEvent{Name: fyne.KeyA})
	focused, ok := c.Focused().(fyne.Shortcutable)
	if !ok || c.Focused() != activeView(d) {
		t.Fatalf("a key pressed with nothing focused should give the view the keyboard, got %T", c.Focused())
	}
	focused.TypedShortcut(&fyne.ShortcutSelectAll{})
	if got := selectedIndices(d); !equalInts(got, []int{0, 1, 2}) {
		t.Fatalf("select all shortcut should select every visible item, got %v", got)
	}
}

func TestFileDialog_HostCanvasShortcutsSurviveTheDialog(t *testing.T) {
	w := newTestWindow(t)
	hostCalls := 0
	w.Canvas().AddShortcut(&fyne.ShortcutSelectAll{}, func(fyne.Shortcut) { hostCalls++ })

	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, makeTree(t, "a.txt"))
	d.Hide()

	w.Canvas().(fyne.Shortcutable).TypedShortcut(&fyne.ShortcutSelectAll{})
	if hostCalls != 1 {
		t.Fatalf("the host's Ctrl+A must still work after the dialog closed, ran %d times", hostCalls)
	}
}

func TestFileList_SelectAllShortcutHandledWhenFocused(t *testing.T) {
	d := newKeyboardNavDialog(t, "a.txt", "b.txt", "c.txt")

	d.fileList.list.TypedShortcut(&fyne.ShortcutSelectAll{})
	if got := selectedIndices(d); !equalInts(got, []int{0, 1, 2}) {
		t.Fatalf("focused list select all should select every visible item, got %v", got)
	}

	d.selected = make(map[string]fyne.URI)
	d.fileList.setView(GridView)
	d.fileList.grid.TypedShortcut(&fyne.ShortcutSelectAll{})
	if got := selectedIndices(d); !equalInts(got, []int{0, 1, 2}) {
		t.Fatalf("focused grid select all should select every visible item, got %v", got)
	}
}

func intRange(start, end int) []int {
	if end < start {
		start, end = end, start
	}
	out := make([]int, 0, end-start+1)
	for i := start; i <= end; i++ {
		out = append(out, i)
	}
	return out
}
