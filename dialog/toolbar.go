package dialog

import (
	"fmt"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// layoutTier is how much room the dialog has. The header and the body adapt
// in two steps as the dialog narrows (never by scrolling the chrome).
type layoutTier int

const (
	tierFull layoutTier = iota
	// tierCompact drops the title and folds the search box into a button
	// that opens it in place of the path bar.
	tierCompact
	// tierTiny also hides the sidebar (its places move to a menu), Back and
	// Forward (their shortcuts still work) and the sort button (Sort By moves
	// into the ⋮ menu), so the current folder keeps its room.
	tierTiny
)

const (
	// compactBelow is where the title and the search box no longer fit
	// beside a usable path bar: just above it the path bar still gets about
	// 220px in a save dialog (which also has a New Folder button).
	compactBelow float32 = 900
	tinyBelow    float32 = 560
	// tierHysteresis keeps a window resized around a breakpoint from
	// flipping back and forth: a tier relaxes only once the dialog is this
	// much wider than its breakpoint.
	tierHysteresis float32 = 16
)

// layoutTierFor picks the tier for a dialog width, given the current one.
func layoutTierFor(width float32, prev layoutTier) layoutTier {
	tierAt := func(w float32) layoutTier {
		switch {
		case w < tinyBelow:
			return tierTiny
		case w < compactBelow:
			return tierCompact
		}
		return tierFull
	}
	t := tierAt(width)
	if t < prev {
		t = max(t, tierAt(width-tierHysteresis))
	}
	return t
}

// header is the dialog's single toolbar row: where you are (Back, Forward,
// Up and the path bar, which doubles as a location entry) and how it is
// shown (search, sort, Grid|List and the ⋮ menu).
type header struct {
	f   *fileDialog
	box *fyne.Container

	title             *widget.Label
	places            *tipButton // tierTiny: the sidebar's places as a menu
	back, forward, up *tipButton
	path              *breadcrumb
	location          *dialogEntry // the path bar's editable form
	search            *typeSearchEntry
	searchBtn         *tipButton // compact tiers: opens the search box
	clear             *iconAction
	sort              *tipButton
	view              *segmented
	newFolder, more   *tipButton
	tier              layoutTier
	locationActive    bool
	searchFocused     bool
	searchOpen        bool // compact: the search box stands in for the path bar
	searchWidth       float32
	// titleFolded and searchFolded: the full tier gave the title's or the
	// search box's room to the path (see plan).
	titleFolded, searchFolded bool
	placeholderFor            string // the folder name the placeholder was made for
	placeholderFittedFor      float32
}

func (f *fileDialog) newHeader() *header {
	h := &header{f: f}
	tips := f.tips
	act := func(fn func()) func() {
		// A toolbar click leaves nothing focused (Button.Tapped clears the
		// focus); hand the keyboard back to the listing unless the action
		// focused something itself, so shortcuts and arrows keep working.
		return func() {
			fn()
			f.ensureFocus()
		}
	}

	h.title = widget.NewLabelWithStyle(f.titleText(), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	h.places = newTipButton(theme.MenuIcon(), lang.L("Places"), "", tips, nil)
	h.places.OnTapped = func() { f.showPlacesMenu(h.places) }
	h.places.Hide()

	h.back = newTipButton(theme.NavigateBackIcon(), lang.L("Back"), shortcutText(actBack), tips, act(f.goBack))
	h.forward = newTipButton(theme.NavigateNextIcon(), lang.L("Forward"), shortcutText(actForward), tips, act(f.goForward))
	h.up = newTipButton(theme.MoveUpIcon(), lang.L("Parent Folder"), shortcutText(actUp), tips, act(f.goUp))
	for _, b := range []*tipButton{h.back, h.forward, h.up} {
		b.Disable()
	}

	h.path = newBreadcrumb(
		func(u fyne.URI) {
			f.navigateTo(u, loadRequest{})
			f.ensureFocus()
		},
		func() { f.showLocationEntry("") },
		f.showHiddenAncestors,
		tips,
	)
	h.location = newDialogEntry()
	h.location.OnSubmitted = f.submitLocation
	h.location.OnChanged = func(string) { tips.hideCallout() }
	h.location.onEscape = f.hideLocationEntry
	h.location.onFocusLost = f.locationFocusLost
	h.location.onShortcut = f.handleShortcut
	h.location.onKey = f.handleTextKey
	h.location.Hide()

	// The icon and clear button must be in place before the entry is first
	// refreshed: Entry only picks its ActionItem up when it creates its
	// renderer (which SetIcon or SetPlaceHolder would do).
	h.search = f.searchEntry
	h.clear = newIconAction(theme.ContentClearIcon(), lang.L("Clear Search"), tips, f.clearSearch)
	h.clear.Hide()
	h.search.Icon = theme.SearchIcon()
	h.search.ActionItem = h.clear
	h.search.onFocusChanged = func(focused bool) {
		h.searchFocused = focused
		f.fileList.setSearchHint(focused && h.search.Text != "")
		h.syncSearch()
	}
	h.searchBtn = newTipButton(theme.SearchIcon(), lang.L("Search"), shortcutText(actFind), tips, h.openSearch)
	h.searchBtn.Hide()

	h.sort = newTipButton(theme.MenuDropDownIcon(), lang.L("Sort"), "", tips, func() { f.showSortMenu(h.sort) })
	h.sort.IconPlacement = widget.ButtonIconTrailingText
	h.syncSort()

	h.view = newSegmented([]segmentItem{
		{icon: theme.GridIcon(), tip: lang.L("Grid View"), hint: shortcutText(actGridView)},
		{icon: theme.ListIcon(), tip: lang.L("List View"), hint: shortcutText(actListView)},
	}, tips, func(i int) {
		view := GridView
		if i == 1 {
			view = ListView
		}
		if view != f.view {
			f.SetView(view)
		}
		f.ensureFocus()
	})
	h.syncView()

	// Open mode reaches New Folder through the ⋮ menu instead.
	if f.isSaveMode() || f.isFolderMode() {
		h.newFolder = newTipButton(theme.FolderNewIcon(), lang.L("New Folder"), shortcutText(actNewFolder), tips, f.showNewFolderDialog)
	}
	h.more = newTipButton(theme.MoreVerticalIcon(), lang.L("More Options"), "", tips, func() { f.showOptionsMenu(h.more) })
	for _, b := range []*tipButton{h.places, h.back, h.forward, h.up, h.searchBtn, h.sort, h.newFolder, h.more} {
		if b != nil {
			b.keys = f
		}
	}

	objects := []fyne.CanvasObject{h.places, h.title, h.back, h.forward, h.up, h.path, h.location, h.search, h.searchBtn, h.sort, h.view}
	if h.newFolder != nil {
		objects = append(objects, h.newFolder)
	}
	h.box = container.New(&headerLayout{h: h}, append(objects, h.more)...)
	return h
}

// titleText names what the dialog is for, unless the host named it.
func (f *fileDialog) titleText() string {
	switch {
	case f.titleOverride != "":
		return f.titleOverride
	case f.isFolderMode():
		return lang.L("Choose Folder")
	case f.isSaveMode():
		return lang.L("Save File")
	case f.allowMultiple:
		return lang.L("Open Files")
	}
	return lang.L("Open File")
}

// setTier adapts the header and body to the dialog's width.
func (h *header) setTier(t layoutTier) {
	if h.tier == t {
		return
	}
	h.tier = t
	setVisible(h.title, t == tierFull && !h.titleFolded)
	setVisible(h.places, t == tierTiny)
	setVisible(h.back, t != tierTiny)
	setVisible(h.forward, t != tierTiny)
	setVisible(h.sort, t != tierTiny)
	if h.f.split != nil {
		h.f.split.setCollapsed(t == tierTiny)
		// A hidden sidebar must not keep the keyboard: hand it to the files.
		if c := h.f.focusCanvas(); t == tierTiny && c != nil && h.f.fileList != nil &&
			h.f.sidebar != nil && c.Focused() == fyne.Focusable(h.f.sidebar.list) {
			h.f.fileList.focusActiveView(c)
		}
	}
	h.syncSearch()
	h.box.Refresh()
}

// setLocationActive swaps the path bar for the location entry.
func (h *header) setLocationActive(on bool) {
	h.locationActive = on
	h.syncSearch()
}

// searchCompact reports whether the search box sits behind a button and
// opens in place of the path bar: in the compact tiers, or when the full
// tier gave its room to the path.
func (h *header) searchCompact() bool {
	return h.tier != tierFull || h.searchFolded
}

// syncSearch decides what fills the middle of the header (the location
// entry, the search box or the path bar) and whether the search box sits on
// the right or behind a button.
func (h *header) syncSearch() {
	compact := h.searchCompact()
	h.searchOpen = compact && (h.searchFocused || h.search.Text != "")
	setVisible(h.clear, h.search.Text != "")
	changed := false
	for _, v := range []struct {
		o  fyne.CanvasObject
		on bool
	}{
		{h.location, h.locationActive},
		{h.path, !h.locationActive && !h.searchOpen},
		{h.search, !compact || h.searchOpen && !h.locationActive},
		{h.searchBtn, compact && !h.searchOpen},
	} {
		if v.o.Visible() != v.on {
			setVisible(v.o, v.on)
			changed = true
		}
	}
	if changed {
		h.box.Refresh()
	}
}

// openSearch shows the search box (in compact tiers it replaces the path
// bar) and gives it the keyboard.
func (h *header) openSearch() {
	if h.searchCompact() && !h.searchOpen {
		h.searchFocused = true // shown before it can receive focus
		h.syncSearch()
	}
	if c := h.f.focusCanvas(); c != nil {
		c.Focus(h.search)
	}
}

// syncSort shows the order in the sort button, e.g. "Name ↑".
func (h *header) syncSort() {
	h.sort.SetText(sortButtonLabel(h.f.sortOrder))
	// The label's width changed; refyne does not lay the row out again on
	// its own, so the button would keep its old width.
	h.relayout()
}

// relayout lays the header row out again after something it measures
// changed (the sort label, the path).
func (h *header) relayout() {
	h.fit()
}

// syncView shows the current view in the Grid|List toggle.
func (h *header) syncView() {
	if h.f.view == GridView {
		h.view.setSelected(0)
	} else {
		h.view.setSelected(1)
	}
}

// updateSearchPlaceholder names the folder being searched, shortened to fit
// the search box: Search in “Documents”.
func (h *header) updateSearchPlaceholder() {
	name := ""
	if segs := h.path.segs; len(segs) > 0 {
		last := segs[len(segs)-1]
		name = last.label
		if name == "" {
			name = last.tip
		}
	}
	width := h.search.Size().Width
	if width <= 0 {
		width = h.searchWidth
	}
	if name == h.placeholderFor && width == h.placeholderFittedFor {
		return
	}
	h.placeholderFor, h.placeholderFittedFor = name, width
	h.search.SetPlaceHolder(searchPlaceholder(name, width-searchChrome()))
}

// searchChrome is the part of the search box's width that is not text: the
// magnifier, the clear button and the paddings.
func searchChrome() float32 {
	return theme.IconInlineSize()*2 + theme.InnerPadding()*3 + theme.Padding()*3
}

// searchPlaceholder fits "Search in “name”" into width, shortening the
// name, or falls back to plain "Search".
func searchPlaceholder(name string, width float32) string {
	plain := lang.L("Search")
	if name == "" || width <= 0 {
		return plain
	}
	pattern := lang.L("Search in “%s”")
	size := theme.TextSize()
	measure := func(s string) float32 { return fyne.MeasureText(s, size, fyne.TextStyle{}).Width }
	full := fmt.Sprintf(pattern, name)
	if measure(full) <= width {
		return full
	}
	room := width - measure(fmt.Sprintf(pattern, ""))
	short := ellipsize(name, room, size)
	if room <= 0 || short == ellipsis {
		return plain
	}
	return fmt.Sprintf(pattern, short)
}

// headerLayout arranges the header row: title and navigation on the left,
// view controls on the right, and the path bar (or the location entry, or
// in compact tiers the open search box) taking the rest in the middle.
// It only moves and resizes; what is visible is decided by header.syncSearch
// and header.setTier, outside layout.
type headerLayout struct {
	h *header
}

func (l *headerLayout) pillHeight() float32 {
	return l.h.search.MinSize().Height
}

func (l *headerLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	h := l.h
	gap := theme.Padding()
	group := gap * 2
	pillH := fyne.Min(l.pillHeight(), size.Height)
	put := func(o fyne.CanvasObject, x, w, ht float32) {
		o.Resize(fyne.NewSize(w, ht))
		o.Move(fyne.NewPos(x, (size.Height-ht)/2))
	}

	// Left: places menu, title, then the navigation buttons side by side.
	x := float32(0)
	for _, o := range []fyne.CanvasObject{h.places, h.title} {
		if o.Visible() {
			ms := o.MinSize()
			put(o, x, ms.Width, ms.Height)
			x += ms.Width + group
		}
	}
	for _, b := range []fyne.CanvasObject{h.back, h.forward, h.up} {
		if b.Visible() {
			ms := b.MinSize()
			put(b, x, ms.Width, ms.Height)
			x += ms.Width
		}
	}
	x += group

	// Right, from the edge inwards: ⋮ and New Folder, Grid|List, sort,
	// then the search box (or its button).
	right := size.Width
	for _, b := range []*tipButton{h.more, h.newFolder} {
		if b != nil {
			ms := b.MinSize()
			right -= ms.Width
			put(b, right, ms.Width, ms.Height)
		}
	}
	right -= group
	vs := h.view.MinSize()
	right -= vs.Width
	put(h.view, right, vs.Width, pillH)
	right -= gap
	if h.sort.Visible() {
		ss := h.sort.MinSize()
		right -= ss.Width
		put(h.sort, right, ss.Width, ss.Height)
		right -= gap
	}

	switch {
	case h.searchBtn.Visible():
		bs := h.searchBtn.MinSize()
		right -= bs.Width
		put(h.searchBtn, right, bs.Width, bs.Height)
		right -= group
	case !h.searchOpen:
		h.searchWidth = h.plan(size.Width).searchWidth
		right -= h.searchWidth
		put(h.search, right, h.searchWidth, pillH)
		right -= group
	}

	// Middle: whatever is showing there takes the remaining width.
	mid := fyne.Max(0, right-x)
	for _, o := range []fyne.CanvasObject{h.path, h.location} {
		put(o, x, mid, pillH)
	}
	if h.searchOpen {
		put(h.search, x, mid, pillH)
	}
}

// headerPlan is what the full tier shows at a width (see header.plan).
type headerPlan struct {
	title, inlineSearch bool
	searchWidth         float32
}

// plan decides, for the full tier at width, whether the title and the
// inline search box are shown and how wide the box is. The whole path has
// priority: the box shrinks to its minimum, then the title gives way, then
// the box folds into a button, before folders collapse into "…". Without
// this a wider dialog could show less of the path than a narrower,
// compact one.
func (h *header) plan(width float32) headerPlan {
	wide := fyne.Max(minSearchWidth, fyne.Min(width*0.2, 240))
	p := headerPlan{title: true, inlineSearch: true, searchWidth: wide}
	if width <= 0 {
		return p
	}
	need := h.path.naturalWidth()
	fitBox := func() bool {
		short := need - h.pathRoom(width, p.title, true, wide)
		p.searchWidth = fyne.Max(minSearchWidth, wide-fyne.Max(0, short))
		return short <= wide-p.searchWidth
	}
	if fitBox() {
		return p
	}
	if p.title = false; fitBox() {
		return p
	}
	p.inlineSearch = false
	return p
}

// pathRoom is the width the middle of the header gets at width with the
// title and the inline search box (searchW wide) shown or not; it mirrors
// headerLayout.Layout.
func (h *header) pathRoom(width float32, title, inlineSearch bool, searchW float32) float32 {
	gap := theme.Padding()
	group := gap * 2
	room := width - group*2 - h.view.MinSize().Width - gap
	if h.places.Visible() {
		room -= h.places.MinSize().Width + group
	}
	if title {
		room -= h.title.MinSize().Width + group
	}
	for _, b := range []fyne.CanvasObject{h.back, h.forward, h.up} {
		if b.Visible() {
			room -= b.MinSize().Width
		}
	}
	for _, b := range []*tipButton{h.more, h.newFolder} {
		if b != nil {
			room -= b.MinSize().Width
		}
	}
	if h.sort.Visible() {
		room -= h.sort.MinSize().Width + gap
	}
	if inlineSearch {
		room -= searchW + group
	} else {
		room -= h.searchBtn.MinSize().Width + group
	}
	return room
}

// fit applies plan to the header at its current width: whether the title
// and the inline search box are shown. It runs outside layout (on resize,
// and when the path or the sort label changes), as layout only moves and
// resizes.
func (h *header) fit() {
	if h.box == nil {
		return
	}
	h.titleFolded, h.searchFolded = false, false
	if h.tier == tierFull {
		p := h.plan(h.box.Size().Width)
		h.titleFolded, h.searchFolded = !p.title, !p.inlineSearch
	}
	setVisible(h.title, h.tier == tierFull && !h.titleFolded)
	h.syncSearch()
	h.box.Layout.Layout(h.box.Objects, h.box.Size())
}

// minSearchWidth is the narrowest the inline search box gets, to make room
// for the path.
const minSearchWidth float32 = 180

// MinSize is the narrowest useful header: the essentials of the tiny tier.
// Wider tiers are only chosen when the dialog has room for them, so the
// header never forces the dialog wider than its window.
func (l *headerLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	h := l.h
	w := h.up.MinSize().Width + h.searchBtn.MinSize().Width + h.view.MinSize().Width +
		h.more.MinSize().Width + theme.Padding()*8 + 96
	ht := fyne.Max(l.pillHeight(), h.more.MinSize().Height)
	return fyne.NewSize(w, ht)
}

// sortButtonLabel is the sort button's text: the field and an arrow for the
// direction.
func sortButtonLabel(order FileSortOrder) string {
	arrow := " ↓"
	if order.ascending() {
		arrow = " ↑"
	}
	return sortFieldName(order.field()) + arrow
}

func sortFieldName(field sortField) string {
	switch field {
	case sortBySize:
		return lang.L("Size")
	case sortByDate:
		return lang.L("Modified")
	case sortByKind:
		return lang.L("Kind")
	}
	return lang.L("Name")
}

// sortDirectionLabels names the two directions in the field's own terms,
// ascending first.
func sortDirectionLabels(field sortField) (asc, desc string) {
	switch field {
	case sortBySize:
		return lang.L("Smallest First"), lang.L("Largest First")
	case sortByDate:
		return lang.L("Oldest First"), lang.L("Newest First")
	}
	return lang.L("A to Z"), lang.L("Z to A")
}

// showSortMenu opens the sort menu under anchor.
func (f *fileDialog) showSortMenu(anchor fyne.CanvasObject) {
	f.ShowMenu(f.sortMenu(), fyne.NewPos(0, anchor.Size().Height), anchor)
}

// sortMenu offers the sort fields (picking the current one again flips the
// direction; another starts in its natural direction), the direction and
// Folders First.
func (f *fileDialog) sortMenu() *fyne.Menu {
	current := f.sortOrder.field()
	ascending := f.sortOrder.ascending()
	var items []*fyne.MenuItem
	for _, field := range []sortField{sortByName, sortByDate, sortBySize, sortByKind} {
		// The names the sort button and the column titles use.
		item := fyne.NewMenuItem(sortFieldName(field), func() {
			if field == current {
				f.setSortOrder(field, !ascending)
			} else {
				f.setSortOrder(field, defaultAscending(field))
			}
		})
		item.Checked = field == current
		items = append(items, item)
	}
	ascLabel, descLabel := sortDirectionLabels(current)
	asc := fyne.NewMenuItem(ascLabel, func() { f.setSortOrder(current, true) })
	asc.Checked = ascending
	desc := fyne.NewMenuItem(descLabel, func() { f.setSortOrder(current, false) })
	desc.Checked = !ascending
	folders := fyne.NewMenuItem(lang.L("Folders First"), func() { f.setFoldersFirst(!f.foldersFirst) })
	folders.Checked = f.foldersFirst

	items = append(items, fyne.NewMenuItemSeparator(), asc, desc, fyne.NewMenuItemSeparator(), folders)
	return fyne.NewMenu("", items...)
}

// showOptionsMenu opens the ⋮ menu under anchor.
func (f *fileDialog) showOptionsMenu(anchor fyne.CanvasObject) {
	f.ShowMenu(f.optionsMenu(), fyne.NewPos(0, anchor.Size().Height), anchor)
}

// optionsMenu is the ⋮ menu: hidden files, zoom, and New Folder in open mode
// (save and folder modes have a toolbar button for it). When the dialog is
// too narrow for the sort button, the sort menu is here too.
func (f *fileDialog) optionsMenu() *fyne.Menu {
	zoomIn := fyne.NewMenuItem(lang.L("Zoom In"), func() { f.adjustZoom(1) })
	zoomIn.Disabled, zoomIn.Shortcut = f.zoomLevel >= len(zoomLevels)-1, shortcutFor(actZoomIn)
	zoomOut := fyne.NewMenuItem(lang.L("Zoom Out"), func() { f.adjustZoom(-1) })
	zoomOut.Disabled, zoomOut.Shortcut = f.zoomLevel <= 0, shortcutFor(actZoomOut)
	reset := fyne.NewMenuItem(lang.L("Reset Zoom"), func() { f.setZoomLevel(defaultZoomLevelIndex) })
	reset.Disabled, reset.Shortcut = f.zoomLevel == defaultZoomLevelIndex, shortcutFor(actZoomReset)

	items := []*fyne.MenuItem{f.hiddenMenuItem(), fyne.NewMenuItemSeparator(), zoomIn, zoomOut, reset}
	if f.header != nil && !f.header.sort.Visible() {
		sortBy := fyne.NewMenuItem(lang.L("Sort By"), nil)
		sortBy.ChildMenu = f.sortMenu()
		items = append([]*fyne.MenuItem{sortBy, fyne.NewMenuItemSeparator()}, items...)
	}
	if !f.isSaveMode() && !f.isFolderMode() {
		newFolder := fyne.NewMenuItem(lang.L("New Folder…"), f.showNewFolderDialog)
		newFolder.Shortcut = shortcutFor(actNewFolder)
		items = append(items, fyne.NewMenuItemSeparator(), newFolder)
	}
	return fyne.NewMenu("", items...)
}

// showHiddenAncestors lists the folders the path bar collapsed into "…",
// nearest first.
func (f *fileDialog) showHiddenAncestors(segs []pathSegment, anchor fyne.CanvasObject) {
	items := make([]*fyne.MenuItem, len(segs))
	for i, seg := range segs {
		label := seg.label
		if label == "" {
			label = seg.tip
		}
		item := fyne.NewMenuItem(label, func() {
			f.navigateTo(seg.uri, loadRequest{})
		})
		item.Icon = seg.icon
		if item.Icon == nil {
			item.Icon = theme.FolderIcon()
		}
		items[i] = item
	}
	f.ShowMenu(fyne.NewMenu("", items...), fyne.NewPos(0, anchor.Size().Height), anchor)
}

// showPlacesMenu offers the sidebar's places while the sidebar is hidden.
func (f *fileDialog) showPlacesMenu(anchor fyne.CanvasObject) {
	if f.sidebar == nil {
		return
	}
	f.ShowMenu(f.sidebar.placesMenu(), fyne.NewPos(0, anchor.Size().Height), anchor)
}

// submitSearch handles Return in the search box: a single match is opened
// (a folder is entered; a file is opened, or in a save dialog picked as the
// name); otherwise the keyboard moves to the results with the highlighted
// match selected.
func (f *fileDialog) submitSearch(string) {
	fl := f.fileList
	if f.searchEntry.Text != "" && len(fl.filtered) == 1 {
		if e := fl.entry(fl.filtered[0]); e.isDir {
			f.navigateToEntry(e)
			f.ensureFocus()
			return
		}
		f.focusSearchResult(0)
		if !f.isSaveMode() {
			f.confirmFromKeyboard()
		}
		return
	}
	f.focusSearchResult(clampIndex(fl.keyboardFocus, len(fl.filtered)))
}

// focusSearchResult moves the keyboard from the search box to item id of
// the results, selecting it when nothing is selected yet.
func (f *fileDialog) focusSearchResult(id int) {
	fl := f.fileList
	if len(fl.filtered) == 0 {
		return
	}
	if len(f.selected) == 0 {
		f.Select(id)
	}
	fl.setFocusVisible(true)
	f.focusFileList(id)
}

// searchKey handles the keys that leave the search box for the results:
// Down and Page Down go to the highlighted match, Up to the last one. Keys
// the box has no use for (F5) run their commands.
func (f *fileDialog) searchKey(name fyne.KeyName) bool {
	fl := f.fileList
	switch name {
	case fyne.KeyDown, fyne.KeyPageDown:
		f.focusSearchResult(clampIndex(fl.keyboardFocus, len(fl.filtered)))
	case fyne.KeyUp:
		f.focusSearchResult(len(fl.filtered) - 1)
	default:
		return f.dispatchKey(name, currentKeyboardModifiers(), false)
	}
	return true
}
