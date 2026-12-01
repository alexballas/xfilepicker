package dialog

import (
	"fmt"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
)

// syncDirLoads makes loadDir list and commit inline instead of on a goroutine.
// Tests set it (see TestMain) so they stay deterministic.
var syncDirLoads bool

// startAsync runs a background listing; tests replace it to choose the order
// in which asynchronous loads complete.
var startAsync = func(fn func()) { go fn() }

// loadingIndicatorDelay keeps fast listings from flashing the loading state.
const loadingIndicatorDelay = 150 * time.Millisecond

type loadKind int

const (
	// loadNavigate shows a folder afresh: the search is cleared and the
	// selection, cursor and scroll start over.
	loadNavigate loadKind = iota
	// loadReload re-lists the current folder and keeps the user's place.
	loadReload
)

// viewState is the part of the view a reload preserves, keyed by URI because
// the reloaded listing may order or contain items differently.
type viewState struct {
	selected   []string // selection keys in display order
	anchor     string
	focused    string // URI under the keyboard cursor
	focusIndex int    // fallback when the focused item is gone
	scroll     float32
}

type loadRequest struct {
	kind     loadKind
	preserve *viewState // reload: restore this view state
	// revealChild is the URI string of an item to select and scroll to once
	// the listing is shown (a new folder, or the folder we came up from).
	revealChild string
	// entry is the folder entry being opened, marked unreadable on failure.
	entry       *fileEntry
	onCommitted func()
	// fromHistory marks a Back/Forward to history position histPos; other
	// navigations become a new history entry. See recordHistory.
	fromHistory bool
	histPos     int
	// fallback is opened instead, quietly, if this folder cannot be (the
	// remembered folder of a dialog that has gone; see Show).
	fallback fyne.URI
}

// loadDir lists dir off the UI thread and shows the result. Navigation is
// all-or-nothing: until the listing succeeds, the current folder, listing and
// selection stay as they are. Every call bumps loadGen, so only the latest
// request ever commits.
func (f *fileDialog) loadDir(dir fyne.URI, req loadRequest) {
	if dir == nil {
		return
	}
	if f.fileList == nil {
		// No UI yet (SetLocation before Show): remember where to start.
		if l, ok := dir.(fyne.ListableURI); ok {
			f.dir = l
		}
		return
	}

	f.loadGen++
	gen := f.loadGen
	f.pendingDir, f.pendingReq = dir, req
	// Capture everything the goroutine needs now; it must not read f.
	opts := listOptions{
		showHidden:  f.showHidden,
		foldersOnly: f.isFolderMode(),
		filter:      f.activeFilter(),
	}

	if syncDirLoads {
		snap, err := listDirectory(dir, opts)
		f.finishLoad(gen, dir, req, snap, err)
		return
	}

	f.startLoadingIndicator(gen)
	startAsync(func() {
		snap, err := listDirectory(dir, opts)
		fyne.Do(func() { f.finishLoad(gen, dir, req, snap, err) })
	})
}

// cancelLoads drops any listing in flight. pendingDir is kept, so showing the
// dialog again resumes the navigation.
func (f *fileDialog) cancelLoads() {
	f.loadGen++
	f.stopLoadingIndicator()
}

// startLoadingIndicator shows the loading state if the load is still running
// after loadingIndicatorDelay. The previous listing stays visible beneath it.
func (f *fileDialog) startLoadingIndicator(gen uint64) {
	f.stopLoadingIndicator()
	f.pendingGen = gen
	f.loadingTimer = time.AfterFunc(loadingIndicatorDelay, func() {
		fyne.Do(func() {
			if f.pendingGen != gen {
				return
			}
			f.loading = true
			f.updateContentState()
		})
	})
}

func (f *fileDialog) stopLoadingIndicator() {
	f.pendingGen = 0
	if f.loadingTimer != nil {
		f.loadingTimer.Stop()
		f.loadingTimer = nil
	}
	if f.loading {
		f.loading = false
		f.updateContentState()
	}
}

func (f *fileDialog) finishLoad(gen uint64, dir fyne.URI, req loadRequest, snap dirSnapshot, err error) {
	if gen != f.loadGen {
		return // superseded by a newer navigation
	}
	f.pendingDir, f.pendingReq = nil, loadRequest{}
	f.stopLoadingIndicator()
	if err != nil {
		f.failLoad(dir, req, snap, err)
		return
	}
	f.commitLoad(snap, req)
}

// commitLoad makes snap the current folder.
func (f *fileDialog) commitLoad(snap dirSnapshot, req loadRequest) {
	// Thumbnails still queued for the old listing are no longer wanted; the
	// new cells request their own. Only this dialog's requests are dropped:
	// the manager is shared with the host app and other dialogs.
	if f.fileList != nil {
		f.fileList.stopThumbnails()
	}
	f.rememberView(req)
	f.searchBackspaced = false
	f.lastLoadErr = nil
	f.retryLoad = nil
	f.hideBanner()
	f.showLocation(snap, req)
	f.recordHistory(req)

	if req.preserve != nil {
		f.restoreViewState(req.preserve)
	}
	if req.revealChild != "" {
		f.revealChild(req.revealChild)
	}
	f.updateFooter()
	f.updateContentState()
	if req.onCommitted != nil {
		req.onCommitted()
	}
}

// failLoad reports a listing error. When nothing has been shown yet, or the
// current folder itself failed, the error replaces the listing; otherwise the
// previous folder stays on screen and a banner explains what went wrong.
func (f *fileDialog) failLoad(dir fyne.URI, req loadRequest, snap dirSnapshot, err error) {
	if fb := req.fallback; fb != nil {
		req.fallback = nil
		f.loadDir(fb, req)
		return
	}
	retry := func() { f.loadDir(dir, req) }

	if snap.dir != nil && (!f.listed || storage.EqualURI(dir, f.dir)) {
		f.rememberView(req)
		f.lastLoadErr = err
		f.retryLoad = retry
		f.hideBanner()
		snap.entries = nil
		f.showLocation(snap, req)
		f.recordHistory(req)
		f.updateFooter()
		f.updateContentState()
		return
	}

	if req.entry != nil {
		// Dim the folder so it reads as inaccessible from now on.
		req.entry.unreadable = true
		f.fileList.refresh()
	}
	// A sidebar pick highlights its place straight away; put the highlight
	// back on the folder that is still shown.
	if f.sidebar != nil {
		f.sidebar.SyncSelection(f.dir)
	}
	f.showBanner(fmt.Sprintf(lang.L("Can’t open “%s”: %s"), dir.Name(), friendlyFSError(err)), retry)
}

// showLocation points the dialog at snap's folder and shows its entries with
// a fresh selection.
func (f *fileDialog) showLocation(snap dirSnapshot, req loadRequest) {
	f.dir = snap.dir
	f.listed = true
	f.lastSnapshot = snap

	if f.header != nil {
		f.header.path.setDir(snap.dir)
		f.header.relayout() // a longer path may take the title's room
		f.header.updateSearchPlaceholder()
	}
	if f.sidebar != nil {
		f.sidebar.SyncSelection(snap.dir)
	}
	if req.kind == loadNavigate {
		f.clearSearchQuietly()
	}

	// Clear the selection before handing over the new listing so its first
	// paint never shows the previous folder's highlight.
	f.selected = make(map[string]fyne.URI)
	f.anchorKey = ""
	f.fileList.setEntries(snap.entries)
}

// clearSearchQuietly empties the search box without re-filtering the listing
// that is about to be replaced.
func (f *fileDialog) clearSearchQuietly() {
	f.fileList.activeFilter = ""
	if f.searchEntry == nil || f.searchEntry.Text == "" {
		return
	}
	f.suppressSearch = true
	f.searchEntry.SetText("")
	f.suppressSearch = false
}

// reload re-lists the current folder, keeping the selection, keyboard cursor
// and scroll position. Used after the dialog itself changes what is shown or
// what is on disk (hidden files, the type filter, New Folder).
func (f *fileDialog) reload() {
	f.reloadRevealing("")
}

// reloadRevealing reloads and then selects and scrolls to the item whose URI
// string is child.
func (f *fileDialog) reloadRevealing(child string) {
	if f.pendingDir != nil {
		// A navigation is still listing: re-run it with the new options
		// rather than re-listing (and staying in) the folder it is leaving.
		f.loadDir(f.pendingDir, f.pendingReq)
		return
	}
	if f.dir == nil {
		return
	}
	f.loadDir(f.dir, loadRequest{kind: loadReload, preserve: f.captureViewState(), revealChild: child})
}

func (f *fileDialog) captureViewState() *viewState {
	if f.fileList == nil {
		return nil
	}
	vs := &viewState{
		anchor:     f.anchorKey,
		focused:    f.fileList.cursorKey(),
		focusIndex: f.fileList.keyboardFocus,
		scroll:     f.fileList.currentScrollOffset(),
	}
	for _, u := range f.fileList.filtered {
		if key := u.String(); f.selected[key] != nil {
			vs.selected = append(vs.selected, key)
		}
	}
	return vs
}

// restoreViewState re-applies vs to the freshly shown listing: items that
// still exist stay selected, the cursor returns to its item (or the nearest
// position) and the scroll offset is restored.
func (f *fileDialog) restoreViewState(vs *viewState) {
	fl := f.fileList
	visible := make(map[string]fyne.URI, len(fl.filtered))
	for _, u := range fl.filtered {
		visible[u.String()] = u
	}
	for _, key := range vs.selected {
		if u, ok := visible[key]; ok {
			f.selected[key] = u
		}
	}
	if _, ok := visible[vs.anchor]; ok {
		f.anchorKey = vs.anchor
	}
	fl.refreshSelection()

	if len(fl.filtered) > 0 {
		id := fl.indexOf(vs.focused)
		if id < 0 {
			id = clampIndex(vs.focusIndex, len(fl.filtered))
		}
		fl.setKeyboardHighlight(id)
	}
	fl.restoreScrollOffset(vs.scroll)
}

// revealChild selects the item whose URI string is key and brings it into
// view under the keyboard cursor. It deliberately does not route through
// Select, which in save mode would overwrite the typed file name.
func (f *fileDialog) revealChild(key string) {
	id := f.fileList.indexOf(key)
	if id < 0 {
		return
	}
	f.selected = map[string]fyne.URI{key: f.fileList.filtered[id]}
	f.anchorKey = key
	f.fileList.setKeyboardHighlight(id) // also repaints the selection
}

// navigateToEntry opens a folder entry from the listing. Failures (for
// example a folder without read permission) leave the current folder in place
// and show the banner; the entry is never treated as a file.
func (f *fileDialog) navigateToEntry(e *fileEntry) {
	f.DismissMenu()
	f.loadDir(e.uri, loadRequest{kind: loadNavigate, entry: e})
}

// showBanner reports msg above the listing; retry, when non-nil, backs the
// Try Again button. The banner hides itself on the next successful load.
func (f *fileDialog) showBanner(msg string, retry func()) {
	if f.banner == nil {
		return
	}
	f.banner.set(msg, f.keepingFocus(retry))
	f.setBannerVisible(true)
}

func (f *fileDialog) hideBanner() {
	f.setBannerVisible(false)
}

// setBannerVisible shows or hides the banner and re-lays out the content
// column, which does not notice a child's visibility change by itself.
func (f *fileDialog) setBannerVisible(visible bool) {
	if f.bannerBox == nil || f.bannerBox.Visible() == visible {
		return
	}
	setVisible(f.bannerBox, visible)
	f.contentArea.Refresh()
}

func (f *fileDialog) updateContentState() {
	if f.contentState == nil || f.fileList == nil {
		return
	}
	spec := f.contentStateSpec()
	spec.onAction = f.keepingFocus(spec.onAction)
	f.contentState.show(spec)
	f.syncListHeader()
}

// keepingFocus wraps the action of a plain button in the content area: the
// button's tap cleared the focus, so the file view gets it back afterwards.
func (f *fileDialog) keepingFocus(action func()) func() {
	if action == nil {
		return nil
	}
	return func() {
		action()
		f.ensureFocus()
	}
}

// contentStateSpec picks the message for the content area, most important
// first. Nothing is shown while items are visible and nothing is loading.
func (f *fileDialog) contentStateSpec() contentStateSpec {
	if f.loading {
		return contentStateSpec{kind: stateLoading, caption: lang.L("Loading…")}
	}
	if err := f.lastLoadErr; err != nil {
		name := ""
		if f.dir != nil {
			name = f.dir.Name()
		}
		return contentStateSpec{
			kind:     stateError,
			icon:     theme.ErrorIcon(),
			title:    fmt.Sprintf(lang.L("Can’t open “%s”"), name),
			caption:  friendlyFSError(err),
			action:   lang.L("Try Again"),
			onAction: f.retryLoad,
		}
	}
	if len(f.fileList.filtered) > 0 {
		return contentStateSpec{kind: stateNone}
	}

	if f.fileList.activeFilter != "" {
		query := ""
		if f.searchEntry != nil {
			query = f.searchEntry.Text
		}
		return contentStateSpec{
			kind:     stateNoResults,
			icon:     theme.SearchIcon(),
			title:    fmt.Sprintf(lang.L("No results for “%s”"), query),
			caption:  lang.L("Press Esc to clear the search"),
			action:   lang.L("Clear Search"),
			onAction: f.clearSearch,
		}
	}

	snap := f.lastSnapshot
	newFolder := contentStateSpec{}
	if f.isSaveMode() || f.isFolderMode() {
		newFolder = contentStateSpec{action: lang.L("New Folder"), onAction: f.showNewFolderDialog}
	}
	switch {
	case f.isFolderMode() && snap.total > snap.hiddenCount:
		// Everything visible here is a file, which folder mode never shows.
		return contentStateSpec{
			kind:     stateNoFolders,
			icon:     theme.FolderOpenIcon(),
			title:    lang.L("No folders here"),
			caption:  lang.L("Only folders can be chosen"),
			action:   newFolder.action,
			onAction: newFolder.onAction,
		}
	case snap.filteredOut > 0:
		caption := fmt.Sprintf(lang.L("%d files hidden by the file type filter"), snap.filteredOut)
		if snap.filteredOut == 1 {
			caption = lang.L("1 file hidden by the file type filter")
		}
		return contentStateSpec{
			kind:     stateFilteredOut,
			icon:     theme.FileIcon(),
			title:    lang.L("No matching files"),
			caption:  caption,
			action:   lang.L("Show All Files"),
			onAction: func() { f.setFilterDisabled(true) },
		}
	case snap.hiddenCount > 0 && !f.showHidden:
		return contentStateSpec{
			kind:     stateOnlyHidden,
			icon:     theme.VisibilityOffIcon(),
			title:    lang.L("Only hidden items here"),
			action:   lang.L("Show Hidden Files"),
			onAction: func() { f.setShowHidden(true) },
		}
	}
	return contentStateSpec{
		kind:     stateEmpty,
		icon:     theme.FolderOpenIcon(),
		title:    lang.L("This folder is empty"),
		action:   newFolder.action,
		onAction: newFolder.onAction,
	}
}

// clearSearch empties the search and gives the keyboard back to the view.
func (f *fileDialog) clearSearch() {
	if f.searchEntry != nil {
		f.searchEntry.SetText("")
	}
	f.restoreFocusAfterSearch()
}
