package dialog

import (
	"cmp"
	"math"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

type fileList struct {
	picker FilePicker

	content *container.Scroll
	view    ViewLayout
	zoom    float32

	files        []fyne.URI
	filtered     []fyne.URI
	activeFilter string

	// entries caches the metadata of every listed URI, keyed by uri.String().
	// setEntries fills it from the background listing; see entry.
	entries map[string]*fileEntry

	// Sorting
	sortOrder    FileSortOrder
	foldersFirst bool

	// Cached widgets
	grid    *pageGridWrap
	list    *pageList
	overlay *selectionOverlay

	// State for drag optimization and click guarding
	lastDragSelection []int
	lastDragTime      time.Time
	dragSelecting     bool
	// dragBase is the selection a Ctrl/Cmd- or Shift-drag adds to (nil for
	// a plain drag, which replaces the selection).
	dragBase []int

	dragStartContent fyne.Position
	dragCurViewport  fyne.Position

	autoScrollAnim     *fyne.Animation
	autoScrollDir      int
	autoScrollVelocity float32
	autoScrollLastTick time.Time

	lastGridViewportWidth float32
	gridCols              int
	keyboardFocus         int

	// viewFocused tracks whether the list or grid holds keyboard focus, and
	// focusVisible whether the keyboard (rather than the pointer) was used
	// last; the focus ring shows only when both are true.
	viewFocused  bool
	focusVisible bool
	// searchHint shows the ring on the cursor item while the user types a
	// search, marking the match Return or Down will pick.
	searchHint bool

	// live holds the cells either view has bound, so selection changes
	// repaint the cells in place (refreshSelection) instead of re-running
	// UpdateItem for the whole view. Cells join it in UpdateItem and leave it
	// when refyne destroys their renderer: the views pool unused cells in a
	// sync.Pool, so a cell dropped from the pool must not be kept alive here.
	live map[*fileItem]struct{}

	// clicks is shared by every cell of both views so double-click detection
	// follows the file under the pointer rather than the recycled cell.
	clicks *clickTracker
}

const (
	gridColumnHysteresisPx float32 = 2.0
	autoScrollBaseFrame            = 30 * time.Millisecond
	autoScrollMaxFrame             = 50 * time.Millisecond
)

// FileSortOrder is a sort field combined with a direction.
type FileSortOrder int

const (
	SortNameAsc FileSortOrder = iota
	SortNameDesc
	SortSizeAsc
	SortSizeDesc
	SortDateAsc
	SortDateDesc
	SortKindAsc
	SortKindDesc
)

const (
	SortFirstModified = SortDateAsc
	SortLastModified  = SortDateDesc
)

// sortField is what the listing is ordered by, independent of direction.
type sortField int

const (
	sortByName sortField = iota
	sortBySize
	sortByDate
	sortByKind
)

// sortOrderFor combines a field and a direction. The FileSortOrder values are
// laid out as ascending/descending pairs per field.
func sortOrderFor(field sortField, ascending bool) FileSortOrder {
	order := FileSortOrder(field) * 2
	if !ascending {
		order++
	}
	return order
}

func (o FileSortOrder) field() sortField { return sortField(o / 2) }
func (o FileSortOrder) ascending() bool  { return o%2 == 0 }

func (o FileSortOrder) valid() bool { return o >= SortNameAsc && o <= SortKindDesc }

func newFileList(p FilePicker) *fileList {
	f := &fileList{
		picker:        p,
		sortOrder:     SortNameAsc,
		foldersFirst:  true,
		zoom:          1.0,
		keyboardFocus: 0,
		clicks:        &clickTracker{},
		live:          make(map[*fileItem]struct{}),
	}

	f.overlay = newSelectionOverlay(nil, f.onSelectionDrag, f.onSelectionEnd)
	f.overlay.onClick = f.wobbleClick

	itemSize := func(view ViewLayout, zoom float32) fyne.Size {
		return f.itemSizeWithZoom(view, zoom)
	}
	createItem := func() fyne.CanvasObject {
		item := newFileItem(f.picker, f.getZoom, itemSize)
		item.clicks = f.clicks
		item.lookup = f.entry
		item.onDestroy = func() { delete(f.live, item) }
		return item
	}
	updateItem := func(id int, o fyne.CanvasObject) {
		item := o.(*fileItem)
		item.id = id
		f.live[item] = struct{}{}
		if id < len(f.filtered) {
			u := f.filtered[id]
			item.setURI(u, f.view)
			item.setVisual(f.visualFor(id, u))
		}
	}

	f.grid = newPageGridWrap(
		func() int { return len(f.filtered) },
		createItem,
		func(id widget.GridWrapItemID, o fyne.CanvasObject) { updateItem(int(id), o) },
		f.pageFromKeyboard,
	)
	f.grid.StretchItems = true
	f.grid.onFocusChanged = f.setViewFocused
	f.grid.OnSelected = func(id widget.GridWrapItemID) {
		// Space on the keyboard-focused item triggers the GridWrap's own
		// single-item selection. Discard that internal highlight and route the
		// intent through the picker so keyboard and mouse share one selection
		// state (and one highlight, drawn by fileItem). See selectFromKeyboard.
		f.grid.UnselectAll()
		f.selectFromKeyboard(int(id))
	}
	f.grid.OnReturn = func(widget.GridWrapItemID) { f.confirmFromKeyboard() }
	f.grid.OnKeyboardNavigated = f.navigateFromKeyboard
	f.grid.OnTypedRune = f.searchFromKeyboard
	f.grid.onArrowKey = f.selectCursorIfNothingSelected
	f.grid.onKey = f.typedKey
	f.grid.onShortcut = f.typedShortcut
	f.grid.onTapped = func(fyne.Position) { f.backgroundTapped() }
	f.grid.onTappedSecondary = func(pos fyne.Position) { f.openBackgroundMenu(pos, f.grid) }

	f.list = newPageList(
		func() int { return len(f.filtered) },
		createItem,
		updateItem,
		f.pageFromKeyboard,
	)
	// Rows are separated by space alone; a contiguous selection is drawn as
	// one block across the gaps (see fileItem.layoutDecorations).
	f.list.HideSeparators = true
	f.list.onFocusChanged = f.setViewFocused
	f.list.OnSelected = func(id widget.ListItemID) {
		// See the GridWrap OnSelected above: keep keyboard selection unified
		// with the picker and avoid a stale widget-owned highlight.
		f.list.UnselectAll()
		f.selectFromKeyboard(int(id))
	}
	f.list.OnReturn = func(widget.ListItemID) { f.confirmFromKeyboard() }
	f.list.OnKeyboardNavigated = f.navigateFromKeyboard
	f.list.OnTypedRune = f.searchFromKeyboard
	f.list.onArrowKey = f.selectCursorIfNothingSelected
	f.list.onKey = f.typedKey
	f.list.onShortcut = f.typedShortcut
	// The list's rows are separated by a thin gap that belongs to the list:
	// a click there counts as one on the row, not beside the items.
	f.list.onTapped = func(pos fyne.Position) {
		id := f.listRowAt(pos)
		if id < 0 {
			f.backgroundTapped()
			return
		}
		if cell := f.cellFor(id); cell != nil {
			cell.click(mouseModifiers())
		}
	}
	f.list.onTappedSecondary = func(pos fyne.Position) {
		if id := f.listRowAt(pos); id >= 0 {
			f.itemMenuAt(id, pos)
			return
		}
		f.openBackgroundMenu(pos, f.list)
	}

	f.content = container.NewScroll(nil)
	return f
}

type pageList struct {
	widget.List
	onPageKey func(fyne.KeyName, fyne.KeyModifier)
	// onArrowKey runs before the List moves its cursor for an arrow key; when
	// it reports true the key is consumed and the cursor stays put.
	onArrowKey func() bool
	// onKey gets every key first and reports whether it took it.
	onKey func(*fyne.KeyEvent) bool
	// onFocusChanged reports keyboard focus arriving and leaving.
	onFocusChanged func(bool)
	// onShortcut gets the shortcuts (List handles none itself).
	onShortcut func(fyne.Shortcut)
	// onTapped and onTappedSecondary get clicks on the empty space around
	// the items; the items themselves sit above the list and take theirs.
	onTapped          func(fyne.Position)
	onTappedSecondary func(fyne.Position)
	cursorShown       bool
}

func newPageList(length func() int, createItem func() fyne.CanvasObject, updateItem func(widget.ListItemID, fyne.CanvasObject), onPageKey func(fyne.KeyName, fyne.KeyModifier)) *pageList {
	l := &pageList{onPageKey: onPageKey}
	l.Length = length
	l.CreateItem = createItem
	l.UpdateItem = updateItem
	l.ExtendBaseWidget(l)
	return l
}

func (l *pageList) CreateRenderer() fyne.WidgetRenderer {
	r := l.List.CreateRenderer()
	l.ExtendBaseWidget(l)
	return r
}

func (l *pageList) MinSize() fyne.Size {
	size := l.List.MinSize()
	l.ExtendBaseWidget(l)
	return size
}

func (l *pageList) TypedKey(event *fyne.KeyEvent) {
	if l.handlePageKey(event.Name, currentKeyboardModifiers()) {
		return
	}
	if l.onKey != nil && l.onKey(event) {
		return
	}
	if isArrowKey(event.Name) && l.onArrowKey != nil && l.onArrowKey() {
		return
	}
	withArrowOnlyNavigation(event.Name, &l.OnKeyboardNavigated, func() { l.List.TypedKey(event) })
}

func (l *pageList) KeyDown(event *fyne.KeyEvent) {
	modifiers := currentKeyboardModifiers()
	if modifiers&cursorModifier == 0 {
		return
	}
	l.handlePageKey(event.Name, modifiers)
}

func (l *pageList) KeyUp(*fyne.KeyEvent) {}

// FocusGained and FocusLost report the focus; the List's own cursor
// highlight follows through showCursor (see fileList.syncCursorHighlight).
func (l *pageList) FocusGained() {
	if l.onFocusChanged != nil {
		l.onFocusChanged(true)
	}
}

func (l *pageList) FocusLost() {
	if l.onFocusChanged != nil {
		l.onFocusChanged(false)
	}
	l.showCursor(false)
}

// showCursor turns the List's highlight of its cursor item on or off. The
// List draws it only between its FocusGained and FocusLost.
func (l *pageList) showCursor(on bool) {
	if on == l.cursorShown {
		return
	}
	l.cursorShown = on
	if on {
		l.List.FocusGained()
	} else {
		l.List.FocusLost()
	}
}

func (l *pageList) TypedShortcut(shortcut fyne.Shortcut) {
	if l.onShortcut != nil {
		l.onShortcut(shortcut)
	}
}

func (l *pageList) Tapped(ev *fyne.PointEvent) {
	if l.onTapped != nil {
		l.onTapped(ev.Position)
	}
}

func (l *pageList) TappedSecondary(ev *fyne.PointEvent) {
	if l.onTappedSecondary != nil {
		l.onTappedSecondary(ev.Position)
	}
}

func (l *pageList) handlePageKey(name fyne.KeyName, modifiers fyne.KeyModifier) bool {
	if name != fyne.KeyPageUp && name != fyne.KeyPageDown {
		return false
	}
	if l.onPageKey != nil {
		l.onPageKey(name, modifiers)
	}
	return true
}

type pageGridWrap struct {
	widget.GridWrap
	onPageKey func(fyne.KeyName, fyne.KeyModifier)
	// The callbacks mirror pageList's.
	onArrowKey        func() bool
	onKey             func(*fyne.KeyEvent) bool
	onFocusChanged    func(bool)
	onShortcut        func(fyne.Shortcut)
	onTapped          func(fyne.Position)
	onTappedSecondary func(fyne.Position)
	cursorShown       bool
}

func newPageGridWrap(length func() int, createItem func() fyne.CanvasObject, updateItem func(widget.GridWrapItemID, fyne.CanvasObject), onPageKey func(fyne.KeyName, fyne.KeyModifier)) *pageGridWrap {
	g := &pageGridWrap{onPageKey: onPageKey}
	g.Length = length
	g.CreateItem = createItem
	g.UpdateItem = updateItem
	g.ExtendBaseWidget(g)
	return g
}

func (g *pageGridWrap) CreateRenderer() fyne.WidgetRenderer {
	r := g.GridWrap.CreateRenderer()
	g.ExtendBaseWidget(g)
	return r
}

func (g *pageGridWrap) MinSize() fyne.Size {
	size := g.GridWrap.MinSize()
	g.ExtendBaseWidget(g)
	return size
}

func (g *pageGridWrap) TypedKey(event *fyne.KeyEvent) {
	if g.handlePageKey(event.Name, currentKeyboardModifiers()) {
		return
	}
	if g.onKey != nil && g.onKey(event) {
		return
	}
	if isArrowKey(event.Name) {
		// GridWrap's Down clamps the cursor to Length()-1, which parks it on -1
		// in an empty folder and then asks UpdateItem to render item -1.
		if g.Length == nil || g.Length() == 0 {
			return
		}
		if g.onArrowKey != nil && g.onArrowKey() {
			return
		}
	}
	withArrowOnlyNavigation(event.Name, &g.OnKeyboardNavigated, func() { g.GridWrap.TypedKey(event) })
}

func (g *pageGridWrap) KeyDown(event *fyne.KeyEvent) {
	modifiers := currentKeyboardModifiers()
	if modifiers&cursorModifier == 0 {
		return
	}
	g.handlePageKey(event.Name, modifiers)
}

func (g *pageGridWrap) KeyUp(*fyne.KeyEvent) {}

// FocusGained, FocusLost and showCursor mirror pageList's.
func (g *pageGridWrap) FocusGained() {
	if g.onFocusChanged != nil {
		g.onFocusChanged(true)
	}
}

func (g *pageGridWrap) FocusLost() {
	if g.onFocusChanged != nil {
		g.onFocusChanged(false)
	}
	g.showCursor(false)
}

func (g *pageGridWrap) showCursor(on bool) {
	if on == g.cursorShown {
		return
	}
	g.cursorShown = on
	if on {
		g.GridWrap.FocusGained()
	} else {
		g.GridWrap.FocusLost()
	}
}

func (g *pageGridWrap) TypedShortcut(shortcut fyne.Shortcut) {
	if g.onShortcut != nil {
		g.onShortcut(shortcut)
	}
}

func (g *pageGridWrap) Tapped(ev *fyne.PointEvent) {
	if g.onTapped != nil {
		g.onTapped(ev.Position)
	}
}

func (g *pageGridWrap) TappedSecondary(ev *fyne.PointEvent) {
	if g.onTappedSecondary != nil {
		g.onTappedSecondary(ev.Position)
	}
}

func (g *pageGridWrap) handlePageKey(name fyne.KeyName, modifiers fyne.KeyModifier) bool {
	if name != fyne.KeyPageUp && name != fyne.KeyPageDown {
		return false
	}
	if g.onPageKey != nil {
		g.onPageKey(name, modifiers)
	}
	return true
}

// withArrowOnlyNavigation runs handle (the embedded widget's TypedKey) with the
// widget's OnKeyboardNavigated callback detached unless name is an arrow key.
// The widgets report navigation whenever their highlight differs after a key,
// but Return and Escape can reload or re-filter the listing, which parks the
// highlight on the first item; that reset must not be mistaken for the user
// arrowing there (it would select an item they never chose).
func withArrowOnlyNavigation(name fyne.KeyName, onNavigated *func(int, fyne.KeyModifier), handle func()) {
	if !isArrowKey(name) {
		saved := *onNavigated
		*onNavigated = nil
		defer func() { *onNavigated = saved }()
	}
	handle()
}

func isArrowKey(name fyne.KeyName) bool {
	switch name {
	case fyne.KeyUp, fyne.KeyDown, fyne.KeyLeft, fyne.KeyRight:
		return true
	}
	return false
}

// mouseModifiers is currentKeyboardModifiers as the driver reports them on
// mouse events: on macOS it reports Cmd as Control there (Control-click
// itself becomes a secondary click).
func mouseModifiers() fyne.KeyModifier {
	mods := currentKeyboardModifiers()
	if runtime.GOOS == "darwin" && mods&fyne.KeyModifierSuper != 0 {
		mods = mods&^fyne.KeyModifierSuper | fyne.KeyModifierControl
	}
	return mods
}

// cellFor returns the cell showing item id in the active view, if any.
func (f *fileList) cellFor(id int) *fileItem {
	if id < 0 || id >= len(f.filtered) {
		return nil
	}
	key := f.filtered[id].String()
	for item := range f.live {
		if item.id == id && item.currentView == f.view && item.uri != nil && item.uri.String() == key && item.Visible() {
			return item
		}
	}
	return nil
}

// currentKeyboardModifiers reports the modifiers held, or none on drivers
// that do not track them (mobile, tests; which replace it).
var currentKeyboardModifiers = func() fyne.KeyModifier {
	if app := fyne.CurrentApp(); app != nil {
		if drv, ok := app.Driver().(desktop.Driver); ok {
			return drv.CurrentKeyModifiers()
		}
	}
	return 0
}

var (
	_ desktop.Keyable        = (*pageList)(nil)
	_ desktop.Keyable        = (*pageGridWrap)(nil)
	_ fyne.Shortcutable      = (*pageList)(nil)
	_ fyne.Shortcutable      = (*pageGridWrap)(nil)
	_ fyne.Tappable          = (*pageList)(nil)
	_ fyne.Tappable          = (*pageGridWrap)(nil)
	_ fyne.SecondaryTappable = (*pageList)(nil)
	_ fyne.SecondaryTappable = (*pageGridWrap)(nil)
)

// selectFromKeyboard routes a selection originating from the underlying
// GridWrap/List keyboard handling (Space on the focused item) through the
// picker, so keyboard and mouse share a single selection state. In
// multi-select mode Space toggles the focused item; otherwise it replaces the
// current selection (ToggleSelection falls back to Select when not
// multi-selecting).
func (f *fileList) selectFromKeyboard(id int) {
	if id < 0 || id >= len(f.filtered) {
		return
	}
	f.keyboardFocus = id
	f.setFocusVisible(true)
	f.picker.ToggleSelection(id)
}

// selectCursorIfNothingSelected handles an arrow key pressed while nothing is
// selected, typically right after entering a folder. Rather than moving the
// cursor away from the item the user can see it parked on, the first arrow
// selects that item (as Nautilus and Finder do); later arrows move as usual.
// It reports whether the key was consumed. Pickers that cannot report their
// selection (test doubles) keep the plain widget behaviour.
func (f *fileList) selectCursorIfNothingSelected() bool {
	p, ok := f.picker.(interface{ hasSelection() bool })
	if !ok || p.hasSelection() || len(f.filtered) == 0 {
		return false
	}
	id := clampIndex(f.keyboardFocus, len(f.filtered))
	f.keyboardFocus = id
	f.setFocusVisible(true)
	f.picker.Select(id)
	return true
}

// pickerHasSelection reports whether the picker currently has anything
// selected. Pickers that cannot tell are treated as having no selection.
func (f *fileList) pickerHasSelection() bool {
	p, ok := f.picker.(interface{ hasSelection() bool })
	return ok && p.hasSelection()
}

// indexOf returns the position of the item whose URI string is key in the
// visible (filtered) items, or -1.
func (f *fileList) indexOf(key string) int {
	if key == "" {
		return -1
	}
	for i, u := range f.filtered {
		if u.String() == key {
			return i
		}
	}
	return -1
}

// cursorKey returns the URI string of the item under the keyboard cursor, or ""
// when the view is empty. Indices go stale whenever f.filtered is rebuilt or
// reordered, so callers capture this before and re-resolve it afterwards.
func (f *fileList) cursorKey() string {
	if f.keyboardFocus < 0 || f.keyboardFocus >= len(f.filtered) {
		return ""
	}
	return f.filtered[f.keyboardFocus].String()
}

// reconcileCursor re-points the keyboard cursor after f.filtered was rebuilt or
// reordered. While something is selected the cursor follows the item it was on
// (keeping the user's context across a sort or a narrowing search) and that
// item is scrolled into view; otherwise the cursor returns to the first item.
func (f *fileList) reconcileCursor(prevKey string) {
	if f.pickerHasSelection() {
		if id := f.indexOf(prevKey); id >= 0 {
			f.setKeyboardHighlight(id)
			return
		}
	}
	f.resetCursor()
}

// resetCursor parks the keyboard cursor on the first item and scrolls both
// views back to the top. Both views are updated so toggling the view later
// does not resurrect a cursor from an earlier listing.
func (f *fileList) resetCursor() {
	f.keyboardFocus = 0
	// SetHighlight is a no-op when the cursor is already on 0, and
	// ScrollToOffset (unlike ScrollToTop) is safe before the first render.
	if f.list != nil {
		if len(f.filtered) > 0 {
			f.list.SetHighlight(0)
		}
		f.list.ScrollToOffset(0)
	}
	if f.grid != nil {
		if len(f.filtered) > 0 {
			f.grid.SetHighlight(0)
		}
		f.grid.ScrollToOffset(0)
	}
}

// typedShortcut handles a shortcut typed in the list or grid: the dialog's
// commands (Ctrl+A, Ctrl+L, Alt+Up...) first, then the Ctrl navigation
// keys. refyne turns every Ctrl/Alt/Cmd combination into a shortcut, so
// Ctrl+arrows never reach TypedKey.
func (f *fileList) typedShortcut(s fyne.Shortcut) {
	if forwardShortcut(f.picker, s) {
		return
	}
	if ks, ok := s.(fyne.KeyboardShortcut); ok {
		f.navigateShortcut(ks.Key(), ks.Mod())
	}
}

// cursorModifier moves the keyboard cursor without touching the selection
// (see navigateShortcut): Ctrl, or Option on macOS, where Cmd with the
// arrows is Finder's navigation (⌘↑ parent, ⌘↓ open) and Control with them
// switches Spaces.
var cursorModifier = func() fyne.KeyModifier {
	if runtime.GOOS == "darwin" {
		return fyne.KeyModifierAlt
	}
	return fyne.KeyModifierControl
}()

// navigateShortcut handles the cursor modifier's navigation keys: the
// arrows, Home and End move the keyboard cursor without touching the
// selection, or with Shift also held extend it; Ctrl+Space (⌥Space on
// macOS) toggles the item under the cursor. On macOS ⌘↓ opens the
// selection, as in Finder.
func (f *fileList) navigateShortcut(key fyne.KeyName, mods fyne.KeyModifier) {
	if runtime.GOOS == "darwin" && key == fyne.KeyDown && mods == fyne.KeyModifierSuper {
		if fd, ok := f.picker.(*fileDialog); ok {
			fd.confirmFromKeyboard()
		}
		return
	}
	cmd := cursorModifier
	if mods&cmd == 0 || mods&^(cmd|fyne.KeyModifierShift) != 0 {
		return
	}
	n := len(f.filtered)
	cur := clampIndex(f.keyboardFocus, n)
	step := 1
	if f.view == GridView && f.grid != nil {
		step = max(1, f.grid.ColumnCount())
	}
	target := cur
	switch key {
	case fyne.KeySpace:
		if mods == cmd && n > 0 {
			f.keyboardFocus = cur
			f.setFocusVisible(true)
			f.picker.ToggleSelection(cur)
		}
		return
	case fyne.KeyUp:
		target -= step
	case fyne.KeyDown:
		target += step
	case fyne.KeyLeft, fyne.KeyRight:
		if f.view != GridView {
			return
		}
		target--
		if key == fyne.KeyRight {
			target += 2
		}
	case fyne.KeyHome:
		target = 0
	case fyne.KeyEnd:
		target = n - 1
	default:
		return
	}
	if n > 0 {
		f.jumpFromKeyboard(clampIndex(target, n), mods)
	}
}

// typedKey handles the keys the list and grid widgets have no use for: Home
// and End, the context menu keys, and the dialog's own (Escape, F5,
// Backspace). It reports whether it took the key.
func (f *fileList) typedKey(ev *fyne.KeyEvent) bool {
	mods := currentKeyboardModifiers()
	switch {
	case ev.Name == fyne.KeyHome || ev.Name == fyne.KeyEnd:
		if n := len(f.filtered); n > 0 {
			target := 0
			if ev.Name == fyne.KeyEnd {
				target = n - 1
			}
			f.jumpFromKeyboard(target, mods)
		}
		return true
	case isContextMenuKey(ev.Name, mods):
		f.contextMenuFromKeyboard()
		return true
	}
	switch ev.Name {
	case fyne.KeySpace, fyne.KeyReturn, fyne.KeyEnter, fyne.KeyUp, fyne.KeyDown, fyne.KeyLeft, fyne.KeyRight:
		return false // the widget's own
	}
	return forwardKey(f.picker, ev)
}

// jumpFromKeyboard moves the keyboard cursor to target and applies the
// modifiers as an arrow key would (select, extend, or move only).
func (f *fileList) jumpFromKeyboard(target int, mods fyne.KeyModifier) {
	f.setKeyboardHighlight(target)
	f.navigateFromKeyboard(target, mods)
}

// backgroundTapped handles a click on the empty space around the items: as
// in file managers it deselects everything, and the view takes the keyboard.
func (f *fileList) backgroundTapped() {
	fd, ok := f.picker.(*fileDialog)
	if !ok {
		return
	}
	f.setFocusVisible(false)
	fd.clearSelection()
	if c := fd.focusCanvas(); c != nil {
		f.focusActiveView(c)
	}
}

// openBackgroundMenu opens the folder's context menu at pos in view.
func (f *fileList) openBackgroundMenu(pos fyne.Position, view fyne.CanvasObject) {
	fd, ok := f.picker.(*fileDialog)
	if !ok {
		return
	}
	f.setFocusVisible(false)
	if c := fd.focusCanvas(); c != nil {
		f.focusActiveView(c)
	}
	fd.showBackgroundMenu(pos, view)
}

// contextMenuFromKeyboard opens the context menu of the item under the
// keyboard cursor (Shift+F10 or the Menu key), just below it, or the
// folder's when it is empty.
func (f *fileList) contextMenuFromKeyboard() {
	fd, ok := f.picker.(*fileDialog)
	if !ok {
		return
	}
	view := f.activeView()
	if len(f.filtered) == 0 {
		pad := theme.Padding() * 2
		fd.ShowMenu(fd.backgroundMenu(), fyne.NewPos(pad, pad), view)
		return
	}
	id := clampIndex(f.keyboardFocus, len(f.filtered))
	fd.selectForMenu(id) // also scrolls it into view
	f.setFocusVisible(true)
	pos, size := f.cellRect(id)
	at := fyne.NewPos(pos.X+size.Width/2, pos.Y+size.Height*0.75)
	if f.view != GridView {
		// Under the start of the name rather than mid-row.
		iconPos, iconSize := iconRect(size, ListView, f.getZoom())
		at.X = pos.X + iconPos.X + iconSize.Width + theme.Padding()
	}
	fd.ShowMenu(fd.itemMenu(f.entry(f.filtered[id])), at, view)
}

// listRowAt returns the list row whose band (the row and the gap below it)
// contains pos, a point in the list, or -1 below the last row.
func (f *fileList) listRowAt(pos fyne.Position) int {
	step := f.itemSizeWithZoom(ListView, f.getZoom()).Height + f.list.Theme().Size(theme.SizeNamePadding)
	y := pos.Y + f.list.GetScrollOffset()
	if y < 0 || step <= 0 {
		return -1
	}
	if id := int(y / step); id < len(f.filtered) {
		return id
	}
	return -1
}

// itemMenuAt opens item id's context menu at pos in the active view, as a
// right-click on its cell does.
func (f *fileList) itemMenuAt(id int, pos fyne.Position) {
	fd, ok := f.picker.(*fileDialog)
	if !ok {
		return
	}
	f.setFocusVisible(false)
	fd.selectForMenu(id)
	fd.ShowMenu(fd.itemMenu(f.entry(f.filtered[id])), pos, f.activeView())
}

// cellRect returns where item id is drawn in the active view, relative to
// the view and after scrolling, using the same geometry as the marquee.
func (f *fileList) cellRect(id int) (fyne.Position, fyne.Size) {
	item := f.getItemSize()
	offset := f.currentScrollOffset()
	if f.view != GridView {
		pad := f.list.Theme().Size(theme.SizeNamePadding)
		return fyne.NewPos(0, float32(id)*(item.Height+pad)-offset), fyne.NewSize(f.list.Size().Width, item.Height)
	}
	pad := f.grid.Theme().Size(theme.SizeNamePadding)
	cols := max(1, f.grid.ColumnCount())
	width := item.Width
	if f.grid.StretchItems {
		width = gridStretchedCellWidth(item.Width, f.grid.Size().Width, pad, cols)
	}
	row, col := id/cols, id%cols
	return fyne.NewPos(float32(col)*(width+pad), float32(row)*(item.Height+pad)-offset), fyne.NewSize(width, item.Height)
}

// cellAt returns the item drawn at pos in the active view (relative to the
// view, after scrolling), or -1 for the space around and between items.
func (f *fileList) cellAt(pos fyne.Position) int {
	id := -1
	if f.view == GridView {
		item := f.getItemSize()
		pad := f.grid.Theme().Size(theme.SizeNamePadding)
		cols := max(1, f.grid.ColumnCount())
		width := item.Width
		if f.grid.StretchItems {
			width = gridStretchedCellWidth(item.Width, f.grid.Size().Width, pad, cols)
		}
		y := pos.Y + f.currentScrollOffset()
		if pos.X >= 0 && y >= 0 && width+pad > 0 && item.Height+pad > 0 {
			if col := int(pos.X / (width + pad)); col < cols {
				id = int(y/(item.Height+pad))*cols + col
			}
		}
	} else {
		id = f.listRowAt(pos)
	}
	if id < 0 || id >= len(f.filtered) {
		return -1
	}
	at, size := f.cellRect(id)
	if pos.X < at.X || pos.Y < at.Y || pos.X >= at.X+size.Width || pos.Y >= at.Y+size.Height {
		return -1
	}
	return id
}

// wobbleClick handles a click that moved a little (enough for refyne to
// start a drag, so no Tapped follows) and began and ended off the items:
// it does what a still click there would.
func (f *fileList) wobbleClick(start, end fyne.Position) {
	if f.cellAt(start) >= 0 || f.cellAt(end) >= 0 {
		return // the item's MouseUp has it
	}
	if f.view == GridView {
		f.grid.onTapped(start)
	} else {
		f.list.onTapped(start)
	}
}

// activeView is the list or the grid, whichever is showing.
func (f *fileList) activeView() fyne.CanvasObject {
	if f.view == GridView {
		return f.grid
	}
	return f.list
}

// searchFromKeyboard forwards a printable character typed while the list/grid
// holds focus to the dialog's type-to-search box. Selecting a file focuses the
// list/grid (so arrow keys keep working), but a focused list/grid otherwise
// swallows typed runes: the canvas-level rune hook only fires when nothing is
// focused, so without this the user would have to click the search box manually
// after selecting. Space is skipped because the list/grid binds it to toggling
// the focused item's selection.
func (f *fileList) searchFromKeyboard(r rune) {
	if r == ' ' {
		return
	}
	if fd, ok := f.picker.(*fileDialog); ok {
		fd.appendRuneToSearch(r)
	}
}

// navigateFromKeyboard handles arrow-key navigation reported by the underlying
// GridWrap/List. The widget has already moved its highlight cursor to id and
// scrolled it into view; here we mirror the move into the picker's selection so
// keyboard navigation matches mouse behaviour, taking the held modifiers into
// account (Nautilus/GNOME Files style):
//
//   - plain arrow: select the newly focused item, replacing the selection,
//     exactly as a single click would.
//   - Shift+arrow: extend the selection range from the anchor to the newly
//     focused item, enabling multi-selection.
//   - Ctrl+arrow (Option on macOS): move the focus cursor only, leaving the
//     selection untouched.
func (f *fileList) navigateFromKeyboard(id int, modifiers fyne.KeyModifier) {
	if id < 0 || id >= len(f.filtered) {
		return
	}

	f.keyboardFocus = id
	f.setFocusVisible(true)
	switch {
	case modifiers&fyne.KeyModifierShift != 0:
		f.picker.ExtendSelection(id)
	case modifiers&cursorModifier != 0:
		// Focus-only move: the selection stays as it is.
	default:
		f.picker.Select(id)
	}
	// Move the focus ring (the selection repaint above may not have run).
	f.refreshSelection()
}

func (f *fileList) pageFromKeyboard(name fyne.KeyName, modifiers fyne.KeyModifier) {
	if len(f.filtered) == 0 {
		return
	}

	current := clampIndex(f.keyboardFocus, len(f.filtered))
	target := f.pageNavigationTarget(current, name)
	if target == current {
		return
	}

	f.setKeyboardHighlight(target)
	f.navigateFromKeyboard(target, modifiers)
}

func (f *fileList) setKeyboardHighlight(id int) {
	if id < 0 || id >= len(f.filtered) {
		return
	}

	f.keyboardFocus = id
	if f.view == GridView && f.grid != nil {
		f.grid.SetHighlight(id)
	} else if f.list != nil {
		f.list.SetHighlight(id)
	}
	f.refreshSelection()
}

func (f *fileList) pageNavigationTarget(current int, name fyne.KeyName) int {
	if len(f.filtered) == 0 {
		return 0
	}

	delta := f.pageNavigationDelta()
	if name == fyne.KeyPageUp {
		delta = -delta
	}
	return clampIndex(current+delta, len(f.filtered))
}

func (f *fileList) pageNavigationDelta() int {
	if f.view == GridView {
		return f.gridPageDelta()
	}
	return f.listPageDelta()
}

func (f *fileList) listPageDelta() int {
	itemSize := f.itemSizeWithZoom(ListView, f.getZoom())
	stepY := itemSize.Height + theme.Padding()
	if f.list != nil {
		stepY = itemSize.Height + f.list.Theme().Size(theme.SizeNamePadding)
	}

	rows := rowsPerPage(f.activeViewportHeight(), stepY)
	return maxInt(1, rows-1)
}

func (f *fileList) gridPageDelta() int {
	cols := 1
	if f.grid != nil {
		cols = f.grid.ColumnCount()
	}
	if cols < 1 {
		itemSize := f.itemSizeWithZoom(GridView, f.getZoom())
		pad := theme.Padding()
		if f.grid != nil {
			pad = f.grid.Theme().Size(theme.SizeNamePadding)
		}
		cols = gridColumnCount(f.gridViewportWidthForLayout(), itemSize.Width, pad)
	}
	if cols < 1 {
		cols = 1
	}

	itemSize := f.itemSizeWithZoom(GridView, f.getZoom())
	stepY := itemSize.Height + theme.Padding()
	if f.grid != nil {
		stepY = itemSize.Height + f.grid.Theme().Size(theme.SizeNamePadding)
	}

	rows := rowsPerPage(f.activeViewportHeight(), stepY)
	return maxInt(1, rows-1) * cols
}

func (f *fileList) activeViewportHeight() float32 {
	if f.view == GridView && f.grid != nil && f.grid.Size().Height > 0 {
		return f.grid.Size().Height
	}
	if f.view != GridView && f.list != nil && f.list.Size().Height > 0 {
		return f.list.Size().Height
	}
	if f.content != nil && f.content.Size().Height > 0 {
		return max32(0, f.content.Size().Height-theme.Padding()*2)
	}
	return 0
}

func rowsPerPage(viewportHeight, stepY float32) int {
	if viewportHeight <= 0 || stepY <= 0 {
		return 1
	}
	rows := int(viewportHeight / stepY)
	if rows < 1 {
		return 1
	}
	return rows
}

// clearWidgetSelection drops any selection the GridWrap/List is tracking
// internally. The picker is the single source of truth for selection, so we
// must not leave a stale widget highlight behind when the contents change
// (e.g. when navigating into a different folder).
func (f *fileList) clearWidgetSelection() {
	if f.grid != nil {
		f.grid.UnselectAll()
	}
	if f.list != nil {
		f.list.UnselectAll()
	}
}

// visualFor computes the selection, focus ring and badge state of item id.
func (f *fileList) visualFor(id int, u fyne.URI) itemVisual {
	v := itemVisual{
		selected: f.picker.IsSelected(u),
		focused:  (f.viewFocused && f.focusVisible || f.searchHint) && id == f.keyboardFocus,
	}
	if !v.selected {
		return v
	}
	if f.view == GridView {
		v.checked = f.picker.IsMultiSelect()
	} else {
		v.joinAbove = id > 0 && f.picker.IsSelected(f.filtered[id-1])
		v.joinBelow = id+1 < len(f.filtered) && f.picker.IsSelected(f.filtered[id+1])
	}
	return v
}

// refreshSelection brings every on-screen cell's selection, focus ring and
// badge up to date, repainting only the cells whose state changed. Selection
// and cursor changes use it instead of refresh, which re-runs UpdateItem for
// every visible cell; refresh remains for data, view and zoom changes.
func (f *fileList) refreshSelection() {
	for item := range f.live {
		id := item.id
		// Skip pooled cells that last showed another view or an item that has
		// since moved; UpdateItem sets them up when they are reused.
		if item.uri == nil || item.currentView != f.view || id < 0 || id >= len(f.filtered) ||
			f.filtered[id].String() != item.uri.String() {
			continue
		}
		item.setVisual(f.visualFor(id, item.uri))
	}
}

// stopThumbnails abandons the thumbnails cells are still waiting for, so
// their settle timers do not queue work for a closed dialog. Those cells
// request them again when they are next bound.
func (f *fileList) stopThumbnails() {
	for item := range f.live {
		if item.thumbTimer != nil || item.thumbCancel != nil && !item.thumbnail.Visible() {
			item.stopThumbnail()
			item.currentPath = "" // defeat setURI's same-item fast path
		}
	}
}

// setViewFocused records whether the list or grid has keyboard focus.
func (f *fileList) setViewFocused(focused bool) {
	f.viewFocused = focused
	f.syncCursorHighlight()
	f.refreshSelection()
}

// syncCursorHighlight shows the views' own cursor highlight (a hover-like
// tint under the keyboard cursor) on the same terms as the focus ring: while
// the view has focus and the keyboard was used last. Otherwise opening the
// dialog, or clicking beside the items, would tint the first item as if the
// pointer rested on it.
func (f *fileList) syncCursorHighlight() {
	on := f.viewFocused && f.focusVisible
	if f.list != nil {
		f.list.showCursor(on && f.view != GridView)
	}
	if f.grid != nil {
		f.grid.showCursor(on && f.view == GridView)
	}
}

// setSearchHint marks the cursor item as the search's pick while typing.
func (f *fileList) setSearchHint(on bool) {
	if f.searchHint == on {
		return
	}
	f.searchHint = on
	f.refreshSelection()
}

// setFocusVisible shows the keyboard focus ring after keyboard use and hides
// it after pointer use, like the web's :focus-visible.
func (f *fileList) setFocusVisible(on bool) {
	if f.focusVisible == on {
		return
	}
	f.focusVisible = on
	f.syncCursorHighlight()
	f.refreshSelection()
}

// confirmFromKeyboard handles Return/Enter pressed while the focused list/grid
// holds keyboard focus, emulating the dialog's confirm (OK) button.
func (f *fileList) confirmFromKeyboard() {
	if fd, ok := f.picker.(*fileDialog); ok {
		fd.confirmFromKeyboard()
	}
}

// focusActiveView gives keyboard focus to whichever of the list/grid is
// currently showing, leaving its highlight cursor untouched so navigation
// resumes from wherever it last was.
func (f *fileList) focusActiveView(c fyne.Canvas) {
	if c == nil {
		return
	}

	var target fyne.Focusable
	if f.view == GridView && f.grid != nil {
		target = f.grid
	} else if f.list != nil {
		target = f.list
	}

	if target != nil {
		c.Focus(target)
	}
}

// focusForKeyboardNav makes the active list/grid the keyboard navigation target
// and moves its highlight cursor to id. It is called when a file is chosen with
// the pointer so that the keyboard takes over from the clicked item without an
// explicit Tab, and without leaving a stray highlight on a different row.
func (f *fileList) focusForKeyboardNav(c fyne.Canvas, id int) {
	if c == nil {
		return
	}

	var target fyne.Focusable
	if f.view == GridView && f.grid != nil {
		f.grid.SetHighlight(id)
		target = f.grid
	} else if f.list != nil {
		f.list.SetHighlight(id)
		target = f.list
	}

	if target != nil {
		if id >= 0 && id < len(f.filtered) {
			f.keyboardFocus = id
		}
		c.Focus(target)
		f.refreshSelection()
	}
}

// focusForKeyboardNavPreserveScroll is used after marquee selection. Setting
// the keyboard highlight scrolls the active widget to the highlighted item, but
// releasing a marquee while auto-scroll is active should leave the viewport
// exactly where auto-scroll ended.
func (f *fileList) focusForKeyboardNavPreserveScroll(c fyne.Canvas, id int) {
	offset := f.currentScrollOffset()
	f.focusForKeyboardNav(c, id)
	f.restoreScrollOffset(offset)
}

func (f *fileList) restoreScrollOffset(offset float32) {
	if f.view == GridView && f.grid != nil {
		f.grid.ScrollToOffset(offset)
		return
	}
	if f.list != nil {
		f.list.ScrollToOffset(offset)
	}
}

func (f *fileList) onResize() {
	if f == nil || f.view != GridView || f.grid == nil {
		return
	}

	width := f.gridViewportWidthForLayout()
	if width <= 0 {
		return
	}

	// Ignore tiny jitter to avoid resize-trigger loops.
	if abs32(width-f.lastGridViewportWidth) < 0.5 {
		return
	}

	// Capture scroll position as a ratio of max scroll before layout changes.
	// Using a ratio rather than an item ID works better when column count
	// changes significantly (which alters row positions).
	oldOffset := f.grid.GetScrollOffset()
	oldMax := f.maxScrollOffset()
	scrollRatio := float32(0)
	if oldMax > 0 {
		scrollRatio = oldOffset / oldMax
	}

	zoom := f.getZoom()
	f.recomputeGridCols(width, zoom)
	f.lastGridViewportWidth = width

	// GridWrap caches its column count and item MinSizes (which we make width-dependent
	// to stretch cells and avoid dead space). Force a recalculation on resize.
	// Refresh re-measures item MinSize (our items depend on viewport width); Resize clears its internal column cache.
	f.grid.Resize(f.grid.Size())

	// Restore scroll position using the same ratio.
	newMax := f.maxScrollOffset()
	if newMax > 0 && scrollRatio > 0 {
		targetOffset := scrollRatio * newMax
		f.grid.ScrollToOffset(targetOffset)
	}
}

func (f *fileList) getZoom() float32 {
	if f.zoom <= 0 {
		return 1.0
	}
	return f.zoom
}

func (f *fileList) setZoom(zoom float32) {
	if zoom <= 0 {
		zoom = 1.0
	}
	if f.zoom == zoom {
		return
	}

	// Zoom should be context-aware: keep the items currently in view centered.
	// We anchor on the item ID at the viewport center (grid uses center column),
	// then scroll so that same item remains at the viewport center after zoom.
	oldZoom := f.getZoom()
	view := f.view
	anchorID := f.centerAnchorID(view, oldZoom)

	f.zoom = zoom
	f.refresh()

	f.scrollCenterOnID(view, anchorID, zoom)
}

func (f *fileList) setView(view ViewLayout) {
	f.view = view
	f.refresh()
	// Each view keeps its own highlight; carry the shared cursor over so the
	// keyboard resumes on the same item after a view toggle.
	f.setKeyboardHighlight(f.keyboardFocus)
	f.syncCursorHighlight()
}

// setEntries replaces the listing with entries produced by listDirectory, so
// sorting and rendering work from cached metadata.
func (f *fileList) setEntries(entries []*fileEntry) {
	f.entries = make(map[string]*fileEntry, len(entries))
	files := make([]fyne.URI, len(entries))
	for i, e := range entries {
		f.entries[e.key] = e
		files[i] = e.uri
	}
	f.showListing(files)
}

// showListing shows a new folder listing: the search stays applied, the
// cursor and scroll return to the top, and stale widget state is dropped.
func (f *fileList) showListing(files []fyne.URI) {
	f.files = files
	// New contents: ensure no widget-owned selection highlight survives from the
	// previous folder. The picker's selection is reset separately on commit.
	f.clearWidgetSelection()
	// The active search stays applied, so reloading the folder (hidden-file
	// toggle, New Folder, SetFilter) never shows items the search box hides.
	f.applyFilter()
	// The cursor starts on the first item of the new listing, in both views.
	f.resetCursor()
	// A click on the previous listing must not pair with one on this listing.
	if f.clicks != nil {
		f.clicks.reset()
	}
	f.refresh()
}

// entry returns the cached metadata for u, building (and caching) it with
// synchronous I/O when u did not come from a background listing.
func (f *fileList) entry(u fyne.URI) *fileEntry {
	key := u.String()
	if e, ok := f.entries[key]; ok {
		return e
	}
	e := entryFromURI(u)
	if f.entries == nil {
		f.entries = make(map[string]*fileEntry)
	}
	f.entries[key] = e
	return e
}

// applyFilter rebuilds f.filtered from f.files using the active search (a
// case-insensitive substring match on the name) and sorts it. It is the only
// place f.filtered is derived, so every reload honours the search.
func (f *fileList) applyFilter() {
	if f.activeFilter == "" {
		f.filtered = make([]fyne.URI, len(f.files))
		copy(f.filtered, f.files)
	} else {
		f.filtered = nil
		for _, file := range f.files {
			if strings.Contains(f.entry(file).lower, f.activeFilter) {
				f.filtered = append(f.filtered, file)
			}
		}
	}
	f.sort()
}

func (f *fileList) setFilter(filter string) {
	cursor := f.cursorKey()
	f.activeFilter = strings.ToLower(filter)
	f.applyFilter()
	f.reconcileCursor(cursor)
	f.refresh()
}

// setSortOrder orders the listing by field in the given direction. The
// keyboard cursor stays on its item (and is scrolled to) while something is
// selected; see reconcileCursor.
func (f *fileList) setSortOrder(field sortField, ascending bool) {
	f.applySort(sortOrderFor(field, ascending), f.foldersFirst)
}

// setFoldersFirst groups folders before files when on; when off, folders and
// files are ordered together.
func (f *fileList) setFoldersFirst(on bool) {
	f.applySort(f.sortOrder, on)
}

func (f *fileList) applySort(order FileSortOrder, foldersFirst bool) {
	if order == f.sortOrder && foldersFirst == f.foldersFirst {
		return
	}
	cursor := f.cursorKey()
	f.sortOrder, f.foldersFirst = order, foldersFirst
	f.sort()
	f.reconcileCursor(cursor)
	f.refresh()
}

// sort orders f.filtered from cached entries only, so it does no I/O.
func (f *fileList) sort() {
	entries := make([]*fileEntry, len(f.filtered))
	for i, u := range f.filtered {
		entries[i] = f.entry(u)
	}

	query := f.activeFilter
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if f.foldersFirst && a.isDir != b.isDir {
			return a.isDir
		}
		// While searching, names starting with the query come first; the
		// chosen order applies within each group.
		if query != "" {
			pa, pb := strings.HasPrefix(a.lower, query), strings.HasPrefix(b.lower, query)
			if pa != pb {
				return pa
			}
		}
		if c := compareEntries(a, b, f.sortOrder); c != 0 {
			return c < 0
		}
		// Stable, direction-independent tie-break: natural name, exact name,
		// then the full URI (same names in different folders, e.g. tests).
		if c := naturalCompare(a.name, b.name); c != 0 {
			return c < 0
		}
		if a.name != b.name {
			return a.name < b.name
		}
		return a.key < b.key
	})

	for i, e := range entries {
		f.filtered[i] = e.uri
	}
}

// compareEntries compares a and b by the order's field and direction. Ties
// return 0 so the caller can break them by name, always ascending.
func compareEntries(a, b *fileEntry, order FileSortOrder) int {
	var c int
	switch order.field() {
	case sortBySize:
		// Folders have no meaningful size: among themselves they tie (and
		// fall back to name), and mixed with files they rank below any file.
		switch {
		case a.isDir && b.isDir:
			c = 0
		case a.isDir != b.isDir:
			c = 1
			if a.isDir {
				c = -1
			}
		default:
			c = cmp.Compare(a.size, b.size)
		}
	case sortByDate:
		// Items whose date is unknown go last in either direction.
		if a.hasInfo != b.hasInfo {
			if a.hasInfo {
				return -1
			}
			return 1
		}
		c = a.modTime.Compare(b.modTime)
	case sortByKind:
		c = strings.Compare(a.ext, b.ext)
	default:
		c = naturalCompare(a.name, b.name)
	}
	if !order.ascending() {
		c = -c
	}
	return c
}

// refresh rebinds every visible cell of the active view (UpdateItem). Use it
// when the items, the view or the zoom change; selection and cursor changes
// only need refreshSelection.
func (f *fileList) refresh() {
	var target fyne.CanvasObject
	if f.view == GridView {
		target = f.grid
	} else {
		target = f.list
	}

	inner := target
	if f.picker.IsMultiSelect() {
		f.overlay.content = target
		inner = f.overlay
	}

	if f.content.Content == nil || !isPadded(f.content.Content, inner) {
		f.content.Content = container.NewPadded(inner)
	}

	f.content.Refresh()
	if f.view == GridView {
		f.lastGridViewportWidth = 0
		f.gridCols = 0
		// Ensure the grid is repainted even if we don't have a viewport size yet (e.g. before first layout).
		f.grid.Refresh()
		// Prime the grid sizing for the current viewport even if the window isn't being resized
		// (e.g. view toggle). This avoids transient column/scrollbar jitter.
		f.onResize()
	} else {
		f.list.Refresh()
	}
}

func isPadded(o fyne.CanvasObject, inner fyne.CanvasObject) bool {
	if p, ok := o.(*fyne.Container); ok {
		return len(p.Objects) > 0 && p.Objects[0] == inner
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (f *fileList) getItemSize() fyne.Size {
	return f.itemSizeWithZoom(f.view, f.getZoom())
}

func (f *fileList) itemSizeWithZoom(view ViewLayout, zoom float32) fyne.Size {
	// Return stable base size. refyne's GridWrap.StretchItems handles stretching at layout time.
	return calculateItemSizeWithZoom(view, zoom)
}

func (f *fileList) gridViewportWidthForLayout() float32 {
	// When the GridWrap is embedded in our outer Scroll (for clipping/overlay),
	// its Size() can temporarily reflect the scroll content size (MinSize) during
	// layout churn. That creates a feedback loop where item MinSize depends on
	// grid Size and scrollbars can oscillate. Use the viewport (Scroll) width
	// instead when available.
	if f != nil && f.content != nil {
		w := f.content.Size().Width
		if w > 0 {
			// content is wrapped in container.NewPadded(...)
			w -= theme.Padding() * 2
			if w > 0 {
				return w
			}
		}
	}
	if f != nil && f.grid != nil {
		return f.grid.Size().Width
	}
	return 0
}

func (f *fileList) recomputeGridCols(viewportWidth float32, zoom float32) {
	if f == nil || f.grid == nil || viewportWidth <= 0 {
		return
	}

	base := calculateItemSizeWithZoom(GridView, zoom)
	pad := f.grid.Theme().Size(theme.SizeNamePadding)
	if pad < 0 {
		pad = 0
	}

	candidate := gridColumnCount(viewportWidth, base.Width, pad)
	if candidate < 1 {
		candidate = 1
	}

	cur := f.gridCols
	if cur < 1 {
		f.gridCols = candidate
		return
	}

	requiredWidth := func(cols int) float32 {
		if cols < 1 {
			return 0
		}
		return float32(cols)*base.Width + float32(cols-1)*pad
	}

	// If current column count no longer fits at base width, we must reduce immediately.
	if viewportWidth < requiredWidth(cur) {
		f.gridCols = candidate
		return
	}

	// Apply hysteresis around the thresholds to prevent rapid toggling.
	switch {
	case candidate > cur:
		next := requiredWidth(cur + 1)
		if viewportWidth < next+gridColumnHysteresisPx {
			candidate = cur
		}
	case candidate < cur:
		this := requiredWidth(cur)
		if viewportWidth > this-gridColumnHysteresisPx {
			candidate = cur
		}
	}

	f.gridCols = candidate
}

func (f *fileList) centerAnchorID(view ViewLayout, zoom float32) int {
	if len(f.filtered) == 0 {
		return 0
	}

	offset := f.currentScrollOffset()

	switch view {
	case GridView:
		if f.grid == nil {
			return 0
		}
		viewport := f.grid.Size()
		pad := f.grid.Theme().Size(theme.SizeNamePadding)
		itemSize := f.itemSizeWithZoom(GridView, zoom)

		cols := gridColumnCount(viewport.Width, itemSize.Width, pad)
		stepX := itemSize.Width + pad
		stepY := itemSize.Height + pad

		centerX := viewport.Width / 2
		centerY := offset + viewport.Height/2

		row := int(centerY / stepY)
		col := int(centerX / stepX)
		id := row*cols + col
		return clampIndex(id, len(f.filtered))
	default:
		if f.list == nil {
			return 0
		}
		viewport := f.list.Size()
		pad := f.list.Theme().Size(theme.SizeNamePadding)
		itemSize := calculateItemSizeWithZoom(ListView, zoom)

		stepY := itemSize.Height + pad
		centerY := offset + viewport.Height/2

		id := int(centerY / stepY)
		return clampIndex(id, len(f.filtered))
	}
}

func (f *fileList) scrollCenterOnID(view ViewLayout, id int, zoom float32) {
	if len(f.filtered) == 0 {
		return
	}
	id = clampIndex(id, len(f.filtered))

	switch view {
	case GridView:
		if f.grid == nil {
			return
		}

		viewport := f.grid.Size()
		pad := f.grid.Theme().Size(theme.SizeNamePadding)
		itemSize := f.itemSizeWithZoom(GridView, zoom)

		// Force column count recalculation for the new item width.
		f.grid.Resize(viewport)

		cols := gridColumnCount(viewport.Width, itemSize.Width, pad)
		if cols < 1 {
			cols = 1
		}
		stepY := itemSize.Height + pad
		rows := (len(f.filtered) + cols - 1) / cols
		contentHeight := float32(rows)*stepY - pad

		row := id / cols
		desiredCenterY := float32(row)*stepY + itemSize.Height/2
		targetOffset := desiredCenterY - viewport.Height/2
		targetOffset = clampOffset(targetOffset, contentHeight-viewport.Height)

		f.grid.ScrollToOffset(targetOffset)
	default:
		if f.list == nil {
			return
		}

		viewport := f.list.Size()
		pad := f.list.Theme().Size(theme.SizeNamePadding)
		itemSize := calculateItemSizeWithZoom(ListView, zoom)

		f.list.Resize(viewport)

		stepY := itemSize.Height + pad
		contentHeight := float32(len(f.filtered))*stepY - pad

		desiredCenterY := float32(id)*stepY + itemSize.Height/2
		targetOffset := desiredCenterY - viewport.Height/2
		targetOffset = clampOffset(targetOffset, contentHeight-viewport.Height)

		f.list.ScrollToOffset(targetOffset)
	}
}

func clampIndex(i int, length int) int {
	if length <= 0 {
		return 0
	}
	if i < 0 {
		return 0
	}
	if i >= length {
		return length - 1
	}
	return i
}

func clampOffset(offset, max float32) float32 {
	if offset < 0 {
		return 0
	}
	if max < 0 {
		return 0
	}
	if offset > max {
		return max
	}
	return offset
}

func gridColumnCount(width, itemWidth, padding float32) int {
	if itemWidth <= 0 {
		return 1
	}
	cols := 1
	if width > itemWidth {
		cols = int((width + padding) / (itemWidth + padding))
		if cols < 1 {
			cols = 1
		}
	}
	return cols
}

// gridStretchedCellWidth returns the on-screen width of a grid cell, accounting
// for GridWrap.StretchItems. When stretching is enabled the grid widens each cell
// so the columns fill the viewport evenly with no dead space on the right. This
// mirrors the formula in refyne's gridWrapLayout.updateGrid so marquee
// hit-testing uses the same cell stride the grid actually rendered; otherwise
// horizontal selection drifts once the window is resized wide enough to stretch.
func gridStretchedCellWidth(baseWidth, viewportWidth, padding float32, cols int) float32 {
	if cols < 1 || viewportWidth <= 0 {
		return baseWidth
	}
	stretched := (viewportWidth - float32(cols-1)*padding) / float32(cols)
	if stretched > baseWidth {
		return stretched
	}
	return baseWidth
}

func (f *fileList) onSelectionDrag(start, cur fyne.Position) {
	if !f.picker.IsMultiSelect() {
		return
	}

	// Mark as actively drag-selecting so MouseUp handlers on items don't override selection.
	// This is important because on some platforms the MouseUp event can fire before DragEnd.
	dragStart := !f.dragSelecting
	f.dragSelecting = true

	if len(f.filtered) == 0 {
		return
	}

	f.dragCurViewport = cur
	if dragStart {
		offset := f.currentScrollOffset()
		f.dragStartContent = fyne.NewPos(start.X, start.Y+offset)
		// A marquee is pointer use, like a click: hide the focus ring.
		f.setFocusVisible(false)
		// With Ctrl/Cmd or Shift held the marquee adds to the selection, as
		// in file managers.
		f.dragBase = nil
		if mouseModifiers()&(fyne.KeyModifierControl|fyne.KeyModifierShift) != 0 {
			f.dragBase = []int{}
			for i, u := range f.filtered {
				if f.picker.IsSelected(u) {
					f.dragBase = append(f.dragBase, i)
				}
			}
		}
	}

	f.updateAutoScroll()
	f.updateDragSelection()
}

func (f *fileList) updateDragSelection() {
	if !f.picker.IsMultiSelect() || !f.dragSelecting || len(f.filtered) == 0 {
		return
	}

	itemSize := f.getItemSize()
	offset := f.currentScrollOffset()

	// Adjust the on-screen selection rectangle so it stays anchored to the original content start position
	// even as the list auto-scrolls.
	startViewportY := f.dragStartContent.Y - offset
	f.overlay.setStartPos(fyne.NewPos(f.dragStartContent.X, startViewportY))

	curContent := fyne.NewPos(f.dragCurViewport.X, f.dragCurViewport.Y+offset)

	tl := fyne.NewPos(min32(f.dragStartContent.X, curContent.X), min32(f.dragStartContent.Y, curContent.Y))
	br := fyne.NewPos(max32(f.dragStartContent.X, curContent.X), max32(f.dragStartContent.Y, curContent.Y))

	var ids []int
	if f.view == GridView {
		pad := f.grid.Theme().Size(theme.SizeNamePadding)

		cols := f.grid.ColumnCount()
		if cols < 1 {
			cols = 1
		}

		// GridWrap.StretchItems widens cells to fill the viewport once the window
		// is wide enough, so the rendered cell stride is larger than the base item
		// width. Hit-test against the same stretched width the grid drew with, or
		// the accumulated per-column error offsets horizontal selection.
		cellWidth := itemSize.Width
		if f.grid.StretchItems {
			cellWidth = gridStretchedCellWidth(itemSize.Width, f.grid.Size().Width, pad, cols)
		}

		stepX := cellWidth + pad
		stepY := itemSize.Height + pad

		// Robust Logic:
		// 1. Calculate the range of rows that the rectangle touches.
		// 2. Iterate only through items in those rows.
		// 3. Perform strict intersection check.

		startRow := int(tl.Y / stepY)
		endRow := int(br.Y / stepY)

		// Clamp rows
		maxRow := (len(f.filtered) - 1) / cols
		if startRow < 0 {
			startRow = 0
		}
		if endRow > maxRow {
			endRow = maxRow
		}

		startCol := int(tl.X / stepX)
		endCol := int(br.X / stepX)
		if startCol < 0 {
			startCol = 0
		}
		if endCol > cols-1 {
			endCol = cols - 1
		}

		for row := startRow; row <= endRow; row++ {
			for col := startCol; col <= endCol; col++ {
				i := row*cols + col
				if i < 0 || i >= len(f.filtered) {
					continue
				}

				x1 := float32(col) * stepX
				y1 := float32(row) * stepY
				x2 := x1 + cellWidth
				y2 := y1 + itemSize.Height

				if x1 < br.X && x2 > tl.X && y1 < br.Y && y2 > tl.Y {
					ids = append(ids, i)
				}
			}
		}

	} else {
		// List view: rows span the full width, so only the rows the
		// rectangle crosses matter. A row is hit unless the rectangle lies
		// entirely in the gap below it.
		pad := f.list.Theme().Size(theme.SizeNamePadding)
		width := f.list.Size().Width
		height := itemSize.Height
		stepY := height + pad

		if br.X > 0 && tl.X < width {
			startRow := int(math.Floor(float64(tl.Y / stepY)))
			if tl.Y-float32(startRow)*stepY >= height {
				startRow++ // starts in the gap after startRow
			}
			endRow := int(math.Floor(float64(br.Y / stepY)))
			if br.Y <= float32(endRow)*stepY {
				endRow-- // ends exactly on the top edge of endRow
			}
			startRow = max(startRow, 0)
			endRow = min(endRow, len(f.filtered)-1)
			for i := startRow; i <= endRow; i++ {
				ids = append(ids, i)
			}
		}
	}

	if f.dragBase != nil {
		// Base first, so the marquee's last item stays the anchor.
		covered := make(map[int]bool, len(ids))
		for _, i := range ids {
			covered[i] = true
		}
		union := make([]int, 0, len(f.dragBase)+len(ids))
		for _, i := range f.dragBase {
			if !covered[i] {
				union = append(union, i)
			}
		}
		ids = append(union, ids...)
	}

	// Optimization: check if selection actually changed
	if sameSelection(f.lastDragSelection, ids) {
		return
	}
	f.lastDragSelection = ids

	f.picker.SelectMultiple(ids)
}

func (f *fileList) onSelectionEnd() {
	f.stopAutoScroll()

	// Hand keyboard focus to the list once the marquee is released, so the
	// keyboard takes over without an explicit Tab (mirrors a pointer click; see
	// fileItem.MouseUp). Park the cursor on the last item the marquee covered,
	// which matches the selection anchor SelectMultiple sets. ids are appended in
	// ascending order, so the final entry is the anchor.
	focusID := -1
	if n := len(f.lastDragSelection); n > 0 {
		focusID = f.lastDragSelection[n-1]
	}

	f.lastDragSelection = nil
	f.dragBase = nil
	f.dragSelecting = false
	f.lastDragTime = time.Now()
	f.overlay.setDebugRects(nil)

	// Only take focus when the marquee actually covered something; an empty drag
	// over blank space shouldn't steal focus.
	if focusID >= 0 {
		if fd, ok := f.picker.(*fileDialog); ok {
			fd.focusFileListPreserveScroll(focusID)
		}
	}
}

func (f *fileList) currentScrollOffset() float32 {
	if f.view == GridView {
		return f.grid.GetScrollOffset()
	}
	return f.list.GetScrollOffset()
}

func (f *fileList) maxScrollOffset() float32 {
	if len(f.filtered) == 0 {
		return 0
	}

	itemSize := f.getItemSize()
	if f.view == GridView {
		pad := f.grid.Theme().Size(theme.SizeNamePadding)
		stepY := itemSize.Height + pad

		cols := f.grid.ColumnCount()
		if cols < 1 {
			cols = 1
		}
		rows := (len(f.filtered) + cols - 1) / cols
		total := float32(rows) * stepY
		max := total - f.grid.Size().Height
		if max < 0 {
			return 0
		}
		return max
	}

	pad := f.list.Theme().Size(theme.SizeNamePadding)
	stepY := itemSize.Height + pad
	total := float32(len(f.filtered)) * stepY
	max := total - f.list.Size().Height
	if max < 0 {
		return 0
	}
	return max
}

func (f *fileList) updateAutoScroll() {
	if !f.dragSelecting {
		f.stopAutoScroll()
		return
	}

	size := f.overlay.Size()
	if size.Height <= 0 {
		f.stopAutoScroll()
		return
	}

	zone := theme.Padding() * 4
	if zone < 24 {
		zone = 24
	}
	if zone > size.Height/2 {
		zone = size.Height / 2
	}

	var dir int
	var intensity float32
	if f.dragCurViewport.Y < zone {
		dir = -1
		intensity = (zone - f.dragCurViewport.Y) / zone
	} else if f.dragCurViewport.Y > size.Height-zone {
		dir = 1
		intensity = (f.dragCurViewport.Y - (size.Height - zone)) / zone
	}
	if intensity > 1 {
		intensity = 1
	}

	if dir == 0 || intensity <= 0 {
		f.stopAutoScroll()
		return
	}

	maxStep := f.getItemSize().Height * 0.5
	if maxStep < 12 {
		maxStep = 12
	}
	if maxStep > 80 {
		maxStep = 80
	}

	f.autoScrollDir = dir
	f.autoScrollVelocity = autoScrollVelocity(intensity * maxStep)
	f.startAutoScroll()
}

func (f *fileList) startAutoScroll() {
	if f.autoScrollAnim != nil {
		return
	}
	f.autoScrollLastTick = time.Now()
	f.autoScrollAnim = fyne.NewAnimation(time.Second, func(float32) {
		f.autoScrollTick()
	})
	f.autoScrollAnim.Curve = fyne.AnimationLinear
	f.autoScrollAnim.RepeatCount = fyne.AnimationRepeatForever
	f.autoScrollAnim.Start()
}

func (f *fileList) stopAutoScroll() {
	if f.autoScrollAnim != nil {
		f.autoScrollAnim.Stop()
		f.autoScrollAnim = nil
	}
	f.autoScrollDir = 0
	f.autoScrollVelocity = 0
	f.autoScrollLastTick = time.Time{}
}

func (f *fileList) autoScrollTick() {
	if !f.dragSelecting || f.autoScrollDir == 0 || f.autoScrollVelocity <= 0 {
		f.stopAutoScroll()
		return
	}

	offset := f.currentScrollOffset()
	maxOffset := f.maxScrollOffset()
	if maxOffset <= 0 {
		f.stopAutoScroll()
		return
	}

	now := time.Now()
	elapsed := now.Sub(f.autoScrollLastTick)
	f.autoScrollLastTick = now
	distance := autoScrollDistance(f.autoScrollVelocity, elapsed)
	if distance <= 0 {
		return
	}

	next := offset + float32(f.autoScrollDir)*distance
	if next < 0 {
		next = 0
	} else if next > maxOffset {
		next = maxOffset
	}

	if next == offset {
		// Hit the end, no need to keep ticking.
		f.stopAutoScroll()
		return
	}

	if f.view == GridView {
		f.grid.ScrollToOffset(next)
	} else {
		f.list.ScrollToOffset(next)
	}

	// Scrolling changes the content coordinates of the current cursor position (viewport + offset),
	// so refresh selection while the pointer is held at the edge.
	f.updateDragSelection()
}

func autoScrollVelocity(stepPerBaseFrame float32) float32 {
	return stepPerBaseFrame / float32(autoScrollBaseFrame.Seconds())
}

func autoScrollDistance(velocity float32, elapsed time.Duration) float32 {
	if elapsed <= 0 || velocity <= 0 {
		return 0
	}
	if elapsed > autoScrollMaxFrame {
		elapsed = autoScrollMaxFrame
	}
	return velocity * float32(elapsed.Seconds())
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func sameSelection(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	// ids are appended in order in loop, so they should be sorted if grid traversal is consistent.
	// Our traversal (row/col or linear) produces sorted indices.
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
