package dialog

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/dialog"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/test"
)

// withModifiers makes currentKeyboardModifiers report mods, as the desktop
// driver does while they are held (the test driver reports none).
func withModifiers(t *testing.T, mods fyne.KeyModifier) {
	t.Helper()
	orig := currentKeyboardModifiers
	currentKeyboardModifiers = func() fyne.KeyModifier { return mods }
	t.Cleanup(func() { currentKeyboardModifiers = orig })
}

// cmdKey is the platform's Ctrl (Cmd on macOS) combination with key, as
// refyne delivers it to TypedShortcut.
func cmdKey(key fyne.KeyName, extra fyne.KeyModifier) fyne.Shortcut {
	return &desktop.CustomShortcut{KeyName: key, Modifier: fyne.KeyModifierShortcutDefault | extra}
}

// cursorKey is the platform's cursor-only chord (Ctrl, or Option on macOS).
func cursorKey(key fyne.KeyName, extra fyne.KeyModifier) fyne.Shortcut {
	return &desktop.CustomShortcut{KeyName: key, Modifier: cursorModifier | extra}
}

func key(name fyne.KeyName) *fyne.KeyEvent { return &fyne.KeyEvent{Name: name} }

// view returns the active list or grid as the widget that receives keys.
func view(d *fileDialog) interface {
	fyne.Focusable
	fyne.Shortcutable
} {
	if d.view == GridView {
		return d.fileList.grid
	}
	return d.fileList.list
}

func TestKeyBindings_AreUnambiguousAndComplete(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		seen := map[string]keyAction{}
		bound := map[keyAction]bool{}
		for _, b := range keyBindings(goos) {
			k := fmt.Sprintf("%s/%d", b.key, b.mods)
			if a, dup := seen[k]; dup {
				t.Errorf("%s: %s bound to both %d and %d", goos, formatShortcut(b.key, b.mods, goos), a, b.action)
			}
			seen[k] = b.action
			bound[b.action] = true
		}
		for a := actBack; a <= actConfirm; a++ {
			if !bound[a] {
				t.Errorf("%s: action %d has no shortcut", goos, a)
			}
		}
	}
	// Hints show each action's first binding.
	for _, tc := range []struct {
		goos string
		a    keyAction
		want string
	}{
		{"linux", actRefresh, "F5"},
		{"darwin", actRefresh, "⌘R"},
		{"linux", actToggleHidden, "Ctrl+H"},
		{"darwin", actToggleHidden, "⇧⌘."},
		{"windows", actNewFolder, "Ctrl+Shift+N"},
		{"linux", actConfirm, "Ctrl+Enter"},
	} {
		for _, b := range keyBindings(tc.goos) {
			if b.action == tc.a {
				if got := formatShortcut(b.key, b.mods, tc.goos); got != tc.want {
					t.Errorf("%s hint for %d = %q, want %q", tc.goos, tc.a, got, tc.want)
				}
				break
			}
		}
	}
}

// The plan's acceptance: with the grid focused, Alt+Up goes to the parent,
// Ctrl+H toggles hidden files, F5 refreshes, Ctrl+2 switches to the list
// (which keeps the keyboard) and Ctrl+L opens the location entry.
func TestShortcuts_FromTheFocusedGrid(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/x.txt", "a/.hidden", "b.txt")
	d.SetView(GridView)
	enterFolder(t, d, "a")
	c := d.focusCanvas()
	if c.Focused() != d.fileList.grid {
		t.Fatalf("the grid should have the keyboard, got %T", c.Focused())
	}

	d.fileList.grid.TypedShortcut(shortcutFor(actToggleHidden))
	if !d.showHidden || indexOfName(d, ".hidden") < 0 {
		t.Fatal("Ctrl+H should show hidden files")
	}
	d.fileList.grid.TypedShortcut(shortcutFor(actToggleHidden))
	if d.showHidden {
		t.Fatal("Ctrl+H again should hide them")
	}

	gen := d.loadGen
	d.fileList.grid.TypedKey(key(fyne.KeyF5))
	if d.loadGen == gen || filepath.Base(d.dir.Path()) != "a" {
		t.Fatal("F5 should re-list the folder")
	}

	d.fileList.grid.TypedShortcut(shortcutFor(actUp))
	if nativePath(d.dir) != root {
		t.Fatalf("Alt+Up should open the parent, at %s", d.dir.Path())
	}

	d.fileList.grid.TypedShortcut(shortcutFor(actListView))
	if d.view != ListView || c.Focused() != d.fileList.list {
		t.Fatalf("Ctrl+2 should switch to the list and give it the keyboard, got %T", c.Focused())
	}
	d.fileList.list.TypedShortcut(shortcutFor(actGridView))
	if d.view != GridView || c.Focused() != d.fileList.grid {
		t.Fatal("Ctrl+1 should switch back to the grid")
	}

	d.fileList.grid.TypedShortcut(shortcutFor(actLocation))
	if !d.header.locationActive || c.Focused() != d.header.location {
		t.Fatal("Ctrl+L should open the location entry")
	}
}

func TestShortcuts_ZoomRefreshAndNewFolder(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	v := view(d)
	v.TypedShortcut(shortcutFor(actZoomIn))
	if d.zoomLevel != defaultZoomLevelIndex+1 {
		t.Fatalf("Ctrl+= should zoom in, level %d", d.zoomLevel)
	}
	v.TypedShortcut(cmdKey(fyne.KeyEqual, fyne.KeyModifierShift)) // Ctrl++ on most layouts
	v.TypedShortcut(shortcutFor(actZoomOut))
	if d.zoomLevel != defaultZoomLevelIndex+1 {
		t.Fatalf("Ctrl++ then Ctrl+- should leave one step in, level %d", d.zoomLevel)
	}
	v.TypedShortcut(shortcutFor(actZoomReset))
	if d.zoomLevel != defaultZoomLevelIndex {
		t.Fatal("Ctrl+0 should reset the zoom")
	}

	gen := d.loadGen
	v.TypedShortcut(cmdKey(fyne.KeyR, 0))
	if d.loadGen == gen {
		t.Fatal("Ctrl+R should refresh")
	}

	v.TypedShortcut(shortcutFor(actNewFolder))
	if top := d.focusCanvas().Overlays().Top(); top == nil || top == fyne.CanvasObject(d.win) {
		t.Fatal("Ctrl+Shift+N should open the New Folder form above the dialog")
	}
}

// The plan's acceptance: in the search box Ctrl+A/C/V still edit the text,
// and Ctrl+L still opens the location entry.
func TestShortcuts_FromTheSearchBox(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "abc.txt", "abd.txt")
	d.allowMultiple = true
	c := d.focusCanvas()
	c.Focus(d.searchEntry)
	d.searchEntry.SetText("ab")

	d.searchEntry.TypedShortcut(&fyne.ShortcutSelectAll{})
	if d.searchEntry.SelectedText() != "ab" || len(d.selected) != 0 {
		t.Fatalf("Ctrl+A in the search box selects its text, not the files: %q, %d files", d.searchEntry.SelectedText(), len(d.selected))
	}
	clip := fyne.CurrentApp().Clipboard()
	clip.SetContent("")
	d.searchEntry.TypedShortcut(&fyne.ShortcutCopy{Clipboard: clip})
	if clip.Content() != "ab" {
		t.Fatalf("Ctrl+C in the search box copies its text, got %q", clip.Content())
	}
	d.searchEntry.TypedKey(key(fyne.KeyBackspace))
	if nativePath(d.dir) != root || d.searchEntry.Text != "" {
		t.Fatal("Backspace in the search box edits the text and never goes up")
	}

	d.searchEntry.TypedShortcut(shortcutFor(actLocation))
	if !d.header.locationActive {
		t.Fatal("Ctrl+L from the search box should open the location entry")
	}
}

func TestFindShortcut_SelectsTheQuery(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "abc.txt", "abd.txt")
	d.searchEntry.SetText("ab")
	c := d.focusCanvas()
	c.Focus(d.fileList.list)

	view(d).TypedShortcut(shortcutFor(actFind))
	if c.Focused() != d.searchEntry || d.searchEntry.SelectedText() != "ab" {
		t.Fatalf("Ctrl+F should focus the search box with its text selected, got %T %q", c.Focused(), d.searchEntry.SelectedText())
	}
	d.searchEntry.TypedKey(key(fyne.KeyEscape))
	if c.Focused() != activeView(d) {
		t.Fatal("Escape should hand the keyboard back to where Ctrl+F came from")
	}

	// From a save dialog's name field, Escape goes back to the name.
	s, _ := openTreeDialog(t, openDialogModeSave, "a.txt")
	s.saveName.TypedShortcut(shortcutFor(actFind))
	if s.focusCanvas().Focused() != s.searchEntry {
		t.Fatal("Ctrl+F works while naming the file")
	}
	s.searchEntry.TypedKey(key(fyne.KeyEscape))
	if got := s.focusCanvas().Focused(); got != s.saveName {
		t.Fatalf("Escape should return to the name field, got %T", got)
	}
}

func TestBackspace_GoesUpUnlessTypingASearch(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/x.txt", "a/y.txt")
	enterFolder(t, d, "a")
	d.searchEntry.SetText("x")
	view(d).TypedKey(key(fyne.KeyBackspace))
	if d.searchEntry.Text != "" || filepath.Base(d.dir.Path()) != "a" {
		t.Fatalf("Backspace from the results should edit the search first, search %q at %s", d.searchEntry.Text, d.dir.Path())
	}
	// Holding Backspace, or one press too many, must not leave the folder
	// once the search is empty: it stops there, as the search box does.
	view(d).TypedKey(key(fyne.KeyBackspace))
	view(d).TypedKey(key(fyne.KeyBackspace))
	if filepath.Base(d.dir.Path()) != "a" {
		t.Fatalf("Backspace right after emptying the search should stay, at %s", d.dir.Path())
	}
	// Any other key ends that: Backspace goes up again.
	view(d).TypedKey(key(fyne.KeyDown))
	view(d).TypedKey(key(fyne.KeyBackspace))
	if nativePath(d.dir) != root {
		t.Fatalf("Backspace should go up, at %s", d.dir.Path())
	}
	if got := d.selectionInOrder(); len(got) != 1 || got[0].Name() != "a" {
		t.Fatalf("going up should select the folder we came from, got %v", got)
	}
}

// Escape peels one layer per press: a menu, the location entry, the search,
// and finally the dialog, which is cancelled with (nil, nil).
func TestEscapeChain(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "apple.txt", "banana.txt")
	cancelled := 0
	d.callback = func(r []fyne.URIReadCloser, err error) {
		if r == nil && err == nil {
			cancelled++
		}
	}
	c := d.focusCanvas()

	d.showBackgroundMenu(fyne.NewPos(10, 10), d.fileList.list)
	d.handleEscape()
	if d.activeMenu != nil || cancelled != 0 {
		t.Fatal("the first Escape should only close the menu")
	}

	d.showLocationEntry("")
	d.header.location.TypedKey(key(fyne.KeyEscape))
	if d.header.locationActive || cancelled != 0 || c.Focused() != activeView(d) {
		t.Fatal("Escape in the location entry should only put the path bar back")
	}

	d.appendRuneToSearch('a')
	if c.Focused() != d.searchEntry {
		t.Fatal("test setup: typing should start a search")
	}
	d.searchEntry.TypedKey(key(fyne.KeyEscape))
	if d.searchEntry.Text != "" || cancelled != 0 || c.Focused() != activeView(d) {
		t.Fatal("one Escape with a search should only clear it and return to the files")
	}

	view(d).TypedKey(key(fyne.KeyEscape))
	if cancelled != 1 || d.shown {
		t.Fatalf("Escape with nothing left to close should cancel the dialog (cancelled %d)", cancelled)
	}
}

func TestEscape_FromTheSidebarAndTheSaveName(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeSave, "a.txt")
	cancelled := false
	d.saveCallback = func(w fyne.URIWriteCloser, err error) { cancelled = w == nil && err == nil }
	d.saveName.TypedKey(key(fyne.KeyEscape))
	if !cancelled {
		t.Fatal("Escape in the file name field should cancel a save dialog")
	}

	d, _ = openTreeDialog(t, openDialogModeFile, "a.txt")
	called := false
	d.callback = func(rs []fyne.URIReadCloser, err error) { closeReaders(rs, err); called = true }
	d.searchEntry.SetText("a")
	d.sidebar.list.TypedKey(key(fyne.KeyEscape))
	if d.searchEntry.Text != "" || called {
		t.Fatal("Escape in the sidebar should clear the search first")
	}
	d.sidebar.list.TypedKey(key(fyne.KeyEscape))
	if !called {
		t.Fatal("then cancel the dialog")
	}
}

// The plan's acceptance: arrow keys work as soon as the dialog opens, and in
// a save dialog typing goes into the name.
func TestInitialFocus(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt", "b.txt")
	if got := d.focusCanvas().Focused(); got != activeView(d) {
		t.Fatalf("an open dialog should start in the file view, got %T", got)
	}
	if len(d.selected) != 0 {
		t.Fatal("nothing is selected on open")
	}
	d.fileList.list.TypedKey(key(fyne.KeyDown))
	if got := selectedIndices(d); !equalInts(got, []int{0}) {
		t.Fatalf("the first arrow should pick the first item, got %v", got)
	}

	s, _ := openTreeDialog(t, openDialogModeSave, "a.txt")
	if got := s.focusCanvas().Focused(); got != s.saveName {
		t.Fatalf("a save dialog should start in the name field, got %T", got)
	}
}

// Focus is never left nil: Button.Tapped and clicks on chrome clear it.
func TestFocusIsNeverLeftNil(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	c := d.focusCanvas()

	backstop := d.content.(*fyne.Container).Objects[0].(*tapBackstop)
	c.Unfocus()
	test.Tap(backstop)
	if c.Focused() != activeView(d) {
		t.Fatalf("a click on chrome should hand the keyboard back to the files, got %T", c.Focused())
	}

	c.Unfocus()
	test.Tap(d.header.sort)
	d.DismissMenu()
	if c.Focused() == nil {
		t.Fatal("closing a toolbar menu should leave the files with the keyboard")
	}

	// While a form is stacked on top, keys belong to it.
	c.Unfocus()
	info := dialog.NewInformation("Hi", "there", d.parent)
	info.Show()
	d.keyDownHook(key(fyne.KeyA))
	info.Hide()
	if c.Focused() != nil {
		t.Fatalf("a key for a dialog above the picker must not move the picker's focus, got %T", c.Focused())
	}
}

// A toolbar or footer button that Tab has focused passes on what it has no
// use for: shortcuts, Escape and typing.
func TestFocusedButtons_PassKeysToTheDialog(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/", "b.txt")
	enterFolder(t, d, "a")
	c := d.focusCanvas()

	c.Focus(d.header.up)
	d.header.up.TypedShortcut(shortcutFor(actLocation))
	if !d.header.locationActive {
		t.Fatal("Ctrl+L from a focused toolbar button should open the location entry")
	}
	d.hideLocationEntry()

	c.Focus(d.header.more)
	d.header.more.TypedRune('b')
	if d.searchEntry.Text != "b" {
		t.Fatalf("typing on a focused button should search, got %q", d.searchEntry.Text)
	}
	d.clearSearch()

	c.Focus(d.header.up)
	d.header.up.TypedKey(key(fyne.KeyBackspace))
	if nativePath(d.dir) != root {
		t.Fatal("Backspace on a focused button should go up")
	}

	cancelled := false
	d.callback = func(r []fyne.URIReadCloser, err error) { cancelled = r == nil && err == nil }
	c.Focus(d.dismiss)
	d.dismiss.TypedKey(key(fyne.KeyEscape))
	if !cancelled {
		t.Fatal("Escape on the focused Cancel button should cancel")
	}
}

func TestSidebar_TypingSearches(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "abc.txt")
	d.focusCanvas().Focus(d.sidebar.list)
	d.sidebar.list.TypedRune('a')
	if d.searchEntry.Text != "a" {
		t.Fatalf("typing with the sidebar focused should search, got %q", d.searchEntry.Text)
	}
}

// refyne turns Ctrl+arrows into shortcuts, so they never reach TypedKey.
func TestCtrlNavigation_MovesTheCursorOnly(t *testing.T) {
	d := shownDialog(t, ListView, true, 6)
	l := d.fileList.list
	d.Select(1)
	d.focusFileList(1)

	l.TypedShortcut(cursorKey(fyne.KeyDown, 0))
	if d.fileList.keyboardFocus != 2 || !equalInts(selectedIndices(d), []int{1}) {
		t.Fatalf("Ctrl+Down should move the cursor only: cursor %d, selection %v", d.fileList.keyboardFocus, selectedIndices(d))
	}
	if !visibleCells(d)[2].visual.focused {
		t.Fatal("the focus ring should follow the cursor")
	}
	l.TypedShortcut(cursorKey(fyne.KeySpace, 0))
	if !equalInts(selectedIndices(d), []int{1, 2}) {
		t.Fatalf("Ctrl+Space should add the cursor item, got %v", selectedIndices(d))
	}
	l.TypedShortcut(cursorKey(fyne.KeyEnd, 0))
	if d.fileList.keyboardFocus != 5 || !equalInts(selectedIndices(d), []int{1, 2}) {
		t.Fatal("Ctrl+End should move the cursor to the last item only")
	}
	l.TypedShortcut(cursorKey(fyne.KeyHome, fyne.KeyModifierShift))
	if !equalInts(selectedIndices(d), []int{0, 1, 2}) {
		t.Fatalf("Ctrl+Shift+Home should extend from the anchor, got %v", selectedIndices(d))
	}
}

func TestCtrlNavigation_GridMovesByRowsAndColumns(t *testing.T) {
	d := shownDialog(t, GridView, true, 20)
	g := d.fileList.grid
	cols := g.ColumnCount()
	if cols < 2 {
		t.Fatalf("test setup: %d columns", cols)
	}
	d.focusFileList(0)
	g.TypedShortcut(cursorKey(fyne.KeyRight, 0))
	g.TypedShortcut(cursorKey(fyne.KeyDown, 0))
	if d.fileList.keyboardFocus != 1+cols || len(d.selected) != 0 {
		t.Fatalf("Ctrl+Right, Ctrl+Down should land on %d without selecting, got %d", 1+cols, d.fileList.keyboardFocus)
	}
}

func TestHomeEnd_SelectAndExtend(t *testing.T) {
	d := shownDialog(t, ListView, true, 6)
	l := d.fileList.list
	d.focusFileList(2)
	l.TypedKey(key(fyne.KeyEnd))
	if !equalInts(selectedIndices(d), []int{5}) || d.fileList.keyboardFocus != 5 {
		t.Fatalf("End should select the last item, got %v", selectedIndices(d))
	}
	withModifiers(t, fyne.KeyModifierShift)
	l.TypedKey(key(fyne.KeyHome))
	if !equalInts(selectedIndices(d), intRange(0, 5)) {
		t.Fatalf("Shift+Home should extend to the first item, got %v", selectedIndices(d))
	}
}

func TestCopyShortcut_CopiesNativePaths(t *testing.T) {
	d := shownDialog(t, ListView, true, 4)
	clip := fyne.CurrentApp().Clipboard()
	clip.SetContent("")
	view(d).TypedShortcut(&fyne.ShortcutCopy{Clipboard: clip})
	if clip.Content() != "" || d.tips.toast.visible() {
		t.Fatalf("Ctrl+C with nothing selected and no cursor shown copies nothing, got %q", clip.Content())
	}
	d.focusFileList(2)
	d.fileList.setFocusVisible(true) // the cursor arrived by keyboard
	view(d).TypedShortcut(&fyne.ShortcutCopy{Clipboard: clip})
	want := filepath.Join(d.dir.Path(), "02.txt")
	if clip.Content() != filepath.FromSlash(want) {
		t.Fatalf("Ctrl+C with nothing selected copies the cursor item, got %q", clip.Content())
	}
	d.SelectMultiple([]int{3, 1})
	view(d).TypedShortcut(&fyne.ShortcutCopy{Clipboard: clip})
	want = filepath.Join(d.dir.Path(), "01.txt") + lineBreak(runtime.GOOS) + filepath.Join(d.dir.Path(), "03.txt")
	if clip.Content() != filepath.FromSlash(want) {
		t.Fatalf("Ctrl+C copies the selection in display order, got %q", clip.Content())
	}
	if !d.tips.toast.visible() || d.tips.toast.text.Text != "2 paths copied" {
		t.Fatalf("a copy should be confirmed, got %q", d.tips.toast.text.Text)
	}
}

func TestConfirmShortcut_ChoosesTheSelectedFolder(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFolder, "a/", "b/")
	var chosen fyne.ListableURI
	d.folderCallback = func(l fyne.ListableURI, err error) { chosen = l }
	d.Select(indexOfName(d, "b"))
	view(d).TypedShortcut(shortcutFor(actConfirm))
	if chosen == nil || chosen.Path() != filepath.ToSlash(filepath.Join(root, "b")) {
		t.Fatalf("Ctrl+Enter should choose the selected folder (Return enters it), got %v", chosen)
	}
}

// A toast's hide that was already queued when a newer toast replaced it
// must not cut the newer one short.
func TestToast_StaleHideKeepsTheNewerToast(t *testing.T) {
	var fired []func()
	orig := startTooltipTimer
	startTooltipTimer = func(_ time.Duration, fn func()) func() {
		fired = append(fired, fn)
		return func() {} // too late to stop: the hide is already queued
	}
	t.Cleanup(func() { startTooltipTimer = orig })

	d := shownDialog(t, ListView, true, 2)
	d.tips.flash(d.contentArea, "first")
	d.tips.flash(d.contentArea, "second")
	fired[0]()
	if !d.tips.toast.visible() || d.tips.toast.text.Text != "second" {
		t.Fatalf("the first toast's hide removed the second, visible=%v %q", d.tips.toast.visible(), d.tips.toast.text.Text)
	}
	fired[1]()
	if d.tips.toast.visible() {
		t.Fatal("the second toast hides after its own delay")
	}
}
