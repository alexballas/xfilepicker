package dialog

import (
	"errors"
	"fmt"
	"image/color"
	"os"
	"runtime"
	"strings"
	"time"

	fyne "github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/dialog"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/layout"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

type openDialogMode int

const (
	openDialogModeFile openDialogMode = iota
	openDialogModeFolder
	openDialogModeSave
)

// ShowFileOpen creates and shows a file dialog allowing the user to choose
// one or more files to open.
func ShowFileOpen(callback func(readers []fyne.URIReadCloser, err error), parent fyne.Window, allowMultiple bool) {
	d := NewFileOpen(callback, parent, allowMultiple)
	d.Show()
}

// NewFileOpen creates a file dialog allowing the user to choose one or more files to open.
func NewFileOpen(callback func(readers []fyne.URIReadCloser, err error), parent fyne.Window, allowMultiple bool) dialog.Dialog {
	d := newDialogBase(parent)
	d.mode = openDialogModeFile
	d.callback = callback
	d.allowMultiple = allowMultiple
	return d
}

// ShowFileSave creates and shows a file dialog allowing the user to choose a file path for saving.
func ShowFileSave(callback func(writer fyne.URIWriteCloser, err error), parent fyne.Window) {
	d := NewFileSave(callback, parent)
	d.Show()
}

// NewFileSave creates a file dialog allowing the user to choose a file path for saving.
func NewFileSave(callback func(writer fyne.URIWriteCloser, err error), parent fyne.Window) dialog.Dialog {
	d := newDialogBase(parent)
	d.mode = openDialogModeSave
	d.saveCallback = callback
	return d
}

// ShowFolderOpen creates and shows a folder dialog allowing the user to choose a folder.
func ShowFolderOpen(callback func(dir fyne.ListableURI, err error), parent fyne.Window) {
	d := NewFolderOpen(callback, parent)
	d.Show()
}

// NewFolderOpen creates a folder dialog allowing the user to choose a single folder.
func NewFolderOpen(callback func(dir fyne.ListableURI, err error), parent fyne.Window) dialog.Dialog {
	d := newDialogBase(parent)
	d.mode = openDialogModeFolder
	d.folderCallback = callback
	return d
}

func newDialogBase(parent fyne.Window) *fileDialog {
	d := &fileDialog{
		parent:   parent,
		selected: make(map[string]fyne.URI),
		dir:      effectiveStartingDir(),
	}
	d.loadPrefs()
	return d
}

type fileDialog struct {
	callback       func([]fyne.URIReadCloser, error)
	folderCallback func(fyne.ListableURI, error)
	saveCallback   func(fyne.URIWriteCloser, error)
	parent         fyne.Window
	dir            fyne.ListableURI

	selected map[string]fyne.URI

	// Components
	sidebar  *sidebar
	fileList *fileList
	header   *header
	split    *sidebarSplit
	tips     *tooltips

	// history is the Back/Forward list; see navigateTo.
	history navHistory
	// locationGen invalidates a location entry probe still running.
	locationGen uint64
	// shown is set while the dialog is on screen, between Show and Hide.
	shown bool

	// UI
	win     *widget.PopUp
	content fyne.CanvasObject
	// overlay is a dialog the picker opened above itself (New Folder,
	// Replace File?), closed along with the picker.
	overlay interface{ Hide() }

	// Footer (footer.go). fileName is the status line's primary text.
	status     *statusBar
	fileName   *widget.Label
	footerRow  *fyne.Container
	filterChip *tipButton
	open       *tipButton
	dismiss    *tipButton

	// Save mode: the name field, the note beside it and their row.
	saveName *dialogEntry
	saveHint *widget.Label
	saveRow  *fyne.Container
	// saveErr is why the last Save failed, shown until the name changes.
	saveErr string
	// lastSaveName is the last typed text that looked like a file name; it
	// comes back after the name field was used to open a folder.
	lastSaveName string
	// watchStop ends the folder watch (see folder_watch.go);
	// checkingFolders are the folders (URI strings) a check is running for.
	watchStop       chan struct{}
	checkingFolders map[string]bool
	// watchCommit is set while a watch reload commits; diskCheck is the
	// last save name checked on disk (see checkSaveName).
	watchCommit bool
	diskCheck   struct {
		key string
		c   saveCheck
	}
	// shownSaveCheck is the save-name check the footer shows.
	shownSaveCheck saveCheck
	// saveNameEdited records a name edit made while a listing was pending,
	// to be revealed when it is shown.
	saveNameEdited bool
	// filterGen counts changes of the active file type filter, so work
	// started under an older one can tell.
	filterGen int
	// revealedSaveKey is the file revealSaveName selected because the typed
	// name matched it; it is deselected when the name moves on.
	revealedSaveKey string
	// nameActive is set when the name field gains the keyboard and cleared
	// when the user selects in the listing: it decides whether the confirm
	// button saves the name or opens a selected folder.
	nameActive bool

	// Overrides from the FileDialog setters.
	confirmText, dismissText, titleOverride string
	onClosed                                func()
	// locationExplicit is set by SetLocation; the remembered folder is
	// used only otherwise, unless forgetLocation opts out of it.
	locationExplicit bool
	forgetLocation   bool

	// contentState shows loading, empty, no-results and error states over the
	// listing; banner reports failed navigation above it (inside bannerBox).
	contentState *contentState
	banner       *errorBanner
	bannerBox    fyne.CanvasObject
	contentArea  *fyne.Container // path bar, banner and listing
	// listHeader is the details view's column header, shown in list view.
	listHeader *listHeader

	view         ViewLayout
	showHidden   bool
	zoomLevel    int
	sortOrder    FileSortOrder
	foldersFirst bool

	// Directory loading; see loadDir. Only the load whose generation equals
	// loadGen may commit.
	loadGen      uint64
	pendingDir   fyne.URI // the folder the latest unfinished load is opening
	pendingReq   loadRequest
	loadingTimer *time.Timer
	loading      bool // the loading indicator is showing
	listed       bool // a folder (or its error state) has been shown
	// lastLoadErr is the error shown in place of the listing, and retryLoad
	// repeats the request that failed.
	lastLoadErr error
	retryLoad   func()
	// lastSnapshot describes the folder on screen (total, hidden and
	// filtered-out counts); its entries belong to fileList.
	lastSnapshot dirSnapshot
	// suppressSearch stops the search box's OnChanged from re-filtering while
	// a navigation clears it.
	suppressSearch bool

	allowMultiple bool
	// anchorKey is the URI string of the Shift-select anchor ("" for none). It
	// is stored by URI, not index, because sorting, searching and reloading
	// reorder the visible items; see anchorIndex.
	anchorKey string

	extensionFilter storage.FileFilter
	// filterDisabled: the user chose All Files in the footer's chip.
	filterDisabled bool

	searchEntry *dialogEntry

	// searchReturnFocus remembers the widget that held keyboard focus when
	// type-to-search stole it (typically the file list or sidebar), so Escape
	// can hand focus back instead of dropping it. nil means focus came from
	// nowhere navigable (e.g. the search box was clicked directly).
	searchReturnFocus fyne.Focusable
	// locationReturnFocus is the widget that had the keyboard when the
	// location entry opened, so closing the entry hands it back.
	locationReturnFocus fyne.Focusable
	// overlayFocus is the control the open overlay (New Folder, Replace
	// File?) starts on; see overlayKey.
	overlayFocus fyne.Focusable
	// searchBackspaced: Backspace in the listing just emptied the search.
	// Until another key or a selection change, Backspace does nothing, so
	// holding it (or one press too many) does not also leave the folder.
	searchBackspaced bool

	originalOnTypedRune func(rune)
	originalOnTypedKey  func(*fyne.KeyEvent)
	originalOnKeyDown   func(*fyne.KeyEvent)
	activeMenu          *widget.PopUpMenu

	mode openDialogMode

	defaultSaveName string
	// confirmOverwrite replaces the Replace File? question in tests; nil
	// asks with confirmOverwriteDialog.
	confirmOverwrite func(target fyne.URI, confirm func(bool))
	desiredSize      fyne.Size
}

func (f *fileDialog) Show() {
	// Showing twice would chain the canvas key hooks to themselves.
	if f.shown {
		return
	}
	if fileOpenOSOverride(f) {
		return
	}
	f.shown = true

	if f.content == nil {
		f.content = f.makeUI()
	}
	c := f.parent.Canvas()
	f.win = widget.NewModalPopUp(f.content, c)
	size := f.desiredSize
	if size.IsZero() {
		size = c.Size()
	}
	if size.IsZero() {
		size = fyne.NewSize(1000, 700)
	}
	f.win.Resize(size)

	f.win.Show()

	// Intercept keys for Type-to-Search
	// NOTE: We register hooks AFTER Show() to capture any hooks that ModalPopUp might set (e.g. for closing on Escape)
	f.originalOnTypedRune = c.OnTypedRune()
	c.SetOnTypedRune(f.typedRuneHook)
	f.originalOnTypedKey = c.OnTypedKey()
	c.SetOnTypedKey(f.typedKeyHook)
	// Desktop only: keys pressed while nothing has focus are handed to the
	// file view before refyne dispatches them; see keyDownHook.
	if dc, ok := c.(desktop.Canvas); ok {
		f.originalOnKeyDown = dc.OnKeyDown()
		dc.SetOnKeyDown(f.keyDownHook)
	}

	// Resume a navigation that was still in flight (SetLocation just before
	// Show, or Hide during a load); reloading f.dir would supersede it.
	// Otherwise start where the last dialog of this kind was confirmed,
	// falling back to f.dir if that folder has gone.
	start := fyne.URI(f.dir)
	req := loadRequest{kind: loadNavigate}
	if f.pendingDir != nil {
		// As it was asked for: a Back or Forward must land on its history
		// entry rather than become a new one.
		start, req = f.pendingDir, f.pendingReq
		// What was to follow the listing (opening or saving a typed path)
		// was abandoned with the dialog: it must not fire on its own now.
		req.onCommitted = nil
	} else if last := f.rememberedFolder(); last != nil {
		req.fallback = start
		start = last
	}
	if f.isSaveMode() {
		req.onCommitted = f.revealSaveName
	}
	f.loadDir(start, req)
	f.startFolderWatch()
	f.focusInitial()
	// Volumes and bookmarks come and go between dialogs: look again.
	f.sidebar.refresh()
}

// Hide closes the dialog without calling its callback. It is safe to call
// at any time, any number of times.
func (f *fileDialog) Hide() {
	f.finish(nil)
}

// Dismiss closes the dialog without calling its callback.
func (f *fileDialog) Dismiss() {
	f.Hide()
}

// finish closes the dialog, then runs deliver (the mode's callback with the
// choice, or with nothing on cancel), then the SetOnClosed callback, once
// per showing.
func (f *fileDialog) finish(deliver func()) {
	wasShown := f.shown
	f.hide()
	if deliver != nil {
		deliver()
	}
	if wasShown && f.onClosed != nil {
		f.onClosed()
	}
}

// hide takes the dialog and everything it opened off screen and stops its
// background work.
func (f *fileDialog) hide() {
	wasShown := f.shown
	// First, so what closes below does not hand focus around.
	f.shown = false
	f.stopFolderWatch()
	f.cancelLoads()
	if f.pendingReq.auto {
		// Not a navigation to resume on the next Show.
		f.pendingDir, f.pendingReq = nil, loadRequest{}
	}
	if f.fileList != nil {
		f.fileList.stopThumbnails()
	}
	f.DismissMenu()
	f.hideLocationEntry()
	if o := f.overlay; o != nil {
		f.overlay, f.overlayFocus = nil, nil
		o.Hide()
	}
	f.tips.hide()
	f.tips.hideFlash()

	// Restore the canvas hooks Show replaced, once.
	if c := f.focusCanvas(); wasShown && c != nil {
		c.SetOnTypedRune(f.originalOnTypedRune)
		c.SetOnTypedKey(f.originalOnTypedKey)
		if dc, ok := c.(desktop.Canvas); ok {
			dc.SetOnKeyDown(f.originalOnKeyDown)
		}
	}

	if f.win != nil {
		f.win.Hide()
	}
}

func (f *fileDialog) MinSize() fyne.Size {
	if f.content == nil {
		f.content = f.makeUI()
	}
	return f.content.MinSize()
}

// SetOnClosed adds a callback that runs whenever the dialog closes, after
// the result callback: on confirm, cancel, Escape, Hide or Dismiss.
func (f *fileDialog) SetOnClosed(closed func()) {
	prev := f.onClosed
	f.onClosed = func() {
		if prev != nil {
			prev()
		}
		closed()
	}
}

// SetDismissText replaces the Cancel button's label.
func (f *fileDialog) SetDismissText(text string) {
	f.dismissText = text
	if f.dismiss != nil {
		f.dismiss.SetText(f.dismissLabel())
	}
}

func (f *fileDialog) dismissLabel() string {
	if f.dismissText != "" {
		return f.dismissText
	}
	return lang.L("Cancel")
}

// SetConfirmText replaces the confirm button's label in every state.
func (f *fileDialog) SetConfirmText(text string) {
	f.confirmText = text
	if f.open != nil {
		f.open.minWidth = f.confirmWidth()
		f.updateFooter()
	}
}

// SetTitleText replaces the dialog's title.
func (f *fileDialog) SetTitleText(text string) {
	f.titleOverride = text
	if f.header != nil {
		f.header.title.SetText(f.titleText())
	}
}

// SetRememberLocation controls whether the dialog opens in the folder last
// confirmed in a dialog of the same kind (the default) when no location was
// set.
func (f *fileDialog) SetRememberLocation(remember bool) {
	f.forgetLocation = !remember
}

func (f *fileDialog) Refresh() {
}

func (f *fileDialog) Resize(size fyne.Size) {
	f.desiredSize = size
	if f.win != nil {
		f.win.Resize(size)
	}
	f.DismissMenu()
}

// FilePicker Interface Implementation

func (f *fileDialog) SetLocation(dir fyne.ListableURI) {
	if dir == nil {
		dir = effectiveStartingDir()
		if dir == nil {
			return
		}
	}

	f.locationExplicit = true
	// The search is cleared (and the sidebar synced) once the folder has
	// been listed; a failed navigation leaves both as they are.
	f.navigateTo(dir, loadRequest{})
}

func (f *fileDialog) SetView(view ViewLayout) {
	f.DismissMenu()
	// The view being hidden must not keep the keyboard (Ctrl+1/Ctrl+2).
	var c fyne.Canvas
	hadFocus := false
	if f.fileList != nil {
		if c = f.focusCanvas(); c != nil {
			focused := c.Focused()
			hadFocus = focused != nil && (focused == fyne.Focusable(f.fileList.list) || focused == fyne.Focusable(f.fileList.grid))
		}
	}
	f.view = view
	fyne.CurrentApp().Preferences().SetInt(viewLayoutKey, int(view))
	if f.fileList == nil {
		// Not built yet: makeUI starts in f.view.
		return
	}
	f.fileList.setView(view)
	if hadFocus {
		f.fileList.focusActiveView(c)
	}
	f.syncListHeader()
	if f.header != nil {
		f.header.syncView()
	}
}

func (f *fileDialog) GetView() ViewLayout {
	return f.view
}

// zoomScale is the item scale of the zoom level; every writer of zoomLevel
// clamps it.
func (f *fileDialog) zoomScale() float32 {
	return zoomLevels[f.zoomLevel]
}

func (f *fileDialog) adjustZoom(steps int) {
	if steps == 0 {
		return
	}
	f.setZoomLevel(f.zoomLevel + steps)
}

func (f *fileDialog) setZoomLevel(level int) {
	level = clampZoomLevelIndex(level)
	if f.zoomLevel == level {
		return
	}

	f.zoomLevel = level
	fyne.CurrentApp().Preferences().SetInt(zoomLevelKey, f.zoomLevel)

	if f.fileList != nil {
		f.fileList.setZoom(f.zoomScale())
	}
}

func (f *fileDialog) IsMultiSelect() bool {
	return f.allowMultiple
}

func (f *fileDialog) isFolderMode() bool {
	return f.mode == openDialogModeFolder
}

func (f *fileDialog) isSaveMode() bool {
	return f.mode == openDialogModeSave
}

func (f *fileDialog) ShowMenu(menu *fyne.Menu, pos fyne.Position, obj fyne.CanvasObject) {
	f.showMenu(menu, func(fyne.Size) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(obj).Add(pos)
	})
}

// showMenuBelow opens menu just below anchor, for header controls.
func (f *fileDialog) showMenuBelow(menu *fyne.Menu, anchor fyne.CanvasObject) {
	f.ShowMenu(menu, fyne.NewPos(0, anchor.Size().Height), anchor)
}

// showMenuAbove opens menu just above anchor, for controls at the bottom of
// the dialog.
func (f *fileDialog) showMenuAbove(menu *fyne.Menu, anchor fyne.CanvasObject) {
	f.showMenu(menu, func(size fyne.Size) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(anchor).SubtractXY(0, size.Height)
	})
}

// showMenu opens menu at the canvas position at returns for its size.
func (f *fileDialog) showMenu(menu *fyne.Menu, at func(fyne.Size) fyne.Position) {
	f.DismissMenu()
	f.tips.hide()

	// A PopUpMenu takes keyboard focus while open (arrows, Return, Escape) and
	// clamps itself to the canvas. It dismisses itself before running an item.
	m := widget.NewPopUpMenu(menu, f.focusCanvas())
	m.OnDismiss = func() {
		m.Hide()
		if f.activeMenu == m {
			f.activeMenu = nil
		}
		// The dialog's own focus survives underneath the menu's overlay, but a
		// menu opened from a toolbar button starts from no focus at all (the
		// button cleared it). Land on the file view so the keyboard keeps working.
		f.ensureFocus()
	}
	f.activeMenu = m
	m.ShowAtPosition(at(m.MinSize()))
}

// DismissMenu closes the open context or options menu, if any. It is safe to
// call repeatedly, including from the menu's own dismissal.
func (f *fileDialog) DismissMenu() {
	if m := f.activeMenu; m != nil {
		f.activeMenu = nil
		m.Hide()
		// Hide skips OnDismiss: keep the keyboard alive here too.
		f.ensureFocus()
	}
}

// ensureFocus gives the file view keyboard focus when the dialog is showing
// and nothing inside it is focused. It keeps the rule that focus is never
// nil while the dialog is up: Button.Tapped and clicks on chrome that cannot
// take focus clear it, which would leave the keyboard dead.
func (f *fileDialog) ensureFocus() {
	if !f.shown || f.win == nil || f.fileList == nil {
		return
	}
	if c := f.focusCanvas(); c != nil && c.Focused() == nil {
		f.fileList.focusActiveView(c)
	}
}

// tapBackstop is an invisible layer under the dialog's content. It takes
// the clicks nothing else does (labels, padding, gaps between controls),
// which refyne answers by clearing the focus, and runs onTap so the dialog
// can hand the keyboard back to the file view.
type tapBackstop struct {
	widget.BaseWidget
	onTap func()
}

func newTapBackstop(onTap func()) *tapBackstop {
	b := &tapBackstop{onTap: onTap}
	b.ExtendBaseWidget(b)
	return b
}

func (b *tapBackstop) Tapped(*fyne.PointEvent) { b.onTap() }

func (b *tapBackstop) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// ownsKeyboard reports whether the dialog is the top-most overlay, i.e. no
// confirm, form or menu is stacked above it. The canvas-level key and rune
// hooks fire whenever the top overlay has nothing focused, so without this
// check Return in the Replace confirm would re-run Save underneath it.
func (f *fileDialog) ownsKeyboard() bool {
	if f.win == nil {
		return false
	}
	c := f.focusCanvas()
	if c == nil {
		return false
	}
	top := c.Overlays().Top()
	return top == nil || top == fyne.CanvasObject(f.win)
}

func (f *fileDialog) Select(id int) {
	f.searchBackspaced = false
	if id < 0 || id >= len(f.fileList.filtered) {
		return
	}
	uri := f.fileList.filtered[id]
	if !f.selectable(uri) {
		// A muted file in a folder dialog: like a click beside the items,
		// so Choose Folder plainly means the folder shown.
		f.clearSelection()
		return
	}
	f.selected = make(map[string]fyne.URI)
	f.selected[uri.String()] = uri
	f.anchorKey = uri.String()
	f.selectionChanged()
}

// selectable reports whether u can be selected: not a file shown muted in a
// folder dialog.
func (f *fileDialog) selectable(u fyne.URI) bool {
	return !f.fileList.entry(u).inert
}

func (f *fileDialog) SelectMultiple(ids []int) {
	if !f.allowMultiple {
		return
	}
	f.selected = make(map[string]fyne.URI)
	for _, id := range ids {
		if id < 0 || id >= len(f.fileList.filtered) {
			continue
		}
		uri := f.fileList.filtered[id]
		if f.selectable(uri) {
			f.selected[uri.String()] = uri
		}
	}
	if n := len(ids); n > 0 && ids[n-1] >= 0 && ids[n-1] < len(f.fileList.filtered) {
		f.anchorKey = f.fileList.filtered[ids[n-1]].String()
	}
	f.selectionChanged()
}

func (f *fileDialog) SelectAll() {
	if !f.allowMultiple || f.fileList == nil || len(f.fileList.filtered) == 0 {
		return
	}

	ids := make([]int, len(f.fileList.filtered))
	for i := range ids {
		ids[i] = i
	}
	f.SelectMultiple(ids)
}

func (f *fileDialog) ToggleSelection(id int) {
	f.searchBackspaced = false
	if !f.allowMultiple {
		f.Select(id)
		return
	}
	if id < 0 || id >= len(f.fileList.filtered) {
		return
	}
	uri := f.fileList.filtered[id]
	if !f.selectable(uri) {
		return
	}
	if f.IsSelected(uri) {
		delete(f.selected, uri.String())
	} else {
		f.selected[uri.String()] = uri
	}
	f.anchorKey = uri.String()
	f.selectionChanged()
}

func (f *fileDialog) ExtendSelection(id int) {
	f.searchBackspaced = false
	if !f.allowMultiple {
		f.Select(id)
		return
	}
	if id < 0 || id >= len(f.fileList.filtered) {
		return
	}

	start := f.anchorIndex()
	if start < 0 {
		// No (visible) anchor: extend from the keyboard cursor, which is where
		// the user's attention is, and make it the anchor for what follows.
		start = clampIndex(f.fileList.keyboardFocus, len(f.fileList.filtered))
		f.anchorKey = f.fileList.filtered[start].String()
	}

	end := id
	if start > end {
		start, end = end, start
	}

	f.selected = make(map[string]fyne.URI)
	for i := start; i <= end; i++ {
		if u := f.fileList.filtered[i]; f.selectable(u) {
			f.selected[u.String()] = u
		}
	}

	f.selectionChanged()
}

func (f *fileDialog) IsSelected(uri fyne.URI) bool {
	_, ok := f.selected[uri.String()]
	return ok
}

// anchorIndex returns the index of the Shift-select anchor among the visible
// items, or -1 when there is none or it is not visible.
func (f *fileDialog) anchorIndex() int {
	if f.fileList == nil {
		return -1
	}
	return f.fileList.indexOf(f.anchorKey)
}

// pruneSelectionToVisible drops selected items the current search hides (as
// Nautilus does), so Open never acts on files the user cannot see. The anchor
// is cleared when its item is hidden.
func (f *fileDialog) pruneSelectionToVisible() {
	if f.fileList == nil || (len(f.selected) == 0 && f.anchorKey == "") {
		return
	}

	visible := make(map[string]struct{}, len(f.fileList.filtered))
	for _, u := range f.fileList.filtered {
		visible[u.String()] = struct{}{}
	}

	if _, ok := visible[f.anchorKey]; !ok {
		f.anchorKey = ""
	}

	changed := false
	for key := range f.selected {
		if _, ok := visible[key]; !ok {
			delete(f.selected, key)
			changed = true
		}
	}
	if changed {
		f.updateFooter()
		f.fileList.refreshSelection()
	}
}

// OpenSelection presses the confirm button, as a double-click does; nothing
// happens while it is disabled.
func (f *fileDialog) OpenSelection() {
	f.confirm()
}

func (f *fileDialog) CopyPath(uri fyne.URI) {
	if uri == nil {
		return
	}
	f.copyPaths([]fyne.URI{uri})
}

// SetFilter shows only the files filter matches; the footer's chip can lift
// it (All Files). Filters run on the listing goroutine and must be safe to
// call from there.
func (f *fileDialog) SetFilter(filter storage.FileFilter) {
	f.extensionFilter = filter
	f.filterGen++
	f.filterDisabled = false
	f.syncFilterChip()
	if f.footerRow != nil {
		f.footerRow.Refresh()
	}
	if f.win != nil {
		f.reload()
	}
}

// SetFileName suggests the file name of a save dialog. It may include a
// folder relative to the current one ("exports/report.txt").
func (f *fileDialog) SetFileName(fileName string) {
	f.defaultSaveName = fileName
	f.lastSaveName = fileName
	if f.saveName != nil {
		f.saveName.SetText(fileName)
	}
}

func (f *fileDialog) typedRuneHook(r rune) {
	if f.originalOnTypedRune != nil {
		f.originalOnTypedRune(r)
	}

	if !f.ownsKeyboard() {
		// Typing goes on in the overlay's field after a click beside it.
		if f.win != nil && f.refocusOverlay() {
			f.overlayFocus.TypedRune(r)
		}
		return
	}

	// Type-to-search starts only from nothing focused or a navigation view
	// (sidebar, file list). The search box handles its own typing, and other
	// fields (New Folder, the location) must not be interfered with.
	focused := f.focusCanvas().Focused()
	navigating := focused == nil ||
		f.sidebar != nil && focused == f.sidebar.list ||
		f.fileList != nil && (focused == f.fileList.list || focused == f.fileList.grid)
	if !navigating {
		return
	}

	f.appendRuneToSearch(r)
}

// appendRuneToSearch switches the dialog into type-to-search mode by focusing the
// search box and appending r to it. It is the shared tail of the type-ahead
// entry points: the canvas-level rune hook (which fires only when nothing is
// focused) and the file list/grid OnTypedRune hooks (which fire when the file
// area holds focus after a selection, where the canvas hook never runs).
func (f *fileDialog) appendRuneToSearch(r rune) {
	if f.searchEntry == nil {
		return
	}
	f.searchBackspaced = false
	if f.searchEntry.Text == "" && f.typedLocationRune(r) {
		return
	}

	c := f.focusCanvas()
	// Remember where focus was before type-to-search steals it so Escape can
	// return the user to the file list/sidebar they were navigating. Only record
	// on the initial steal: once the search box holds focus, later runes must not
	// overwrite the origin with the search box itself.
	if focused := c.Focused(); focused != f.searchEntry {
		f.searchReturnFocus = focused
	}

	if f.header != nil {
		f.header.openSearch()
	}
	c.Focus(f.searchEntry)
	f.searchEntry.SetText(f.searchEntry.Text + string(r))
	f.searchEntry.CursorColumn = len(f.searchEntry.Text)
	f.searchEntry.Refresh()
}

// typedLocationRune starts typing a location when r begins a path ("/" or
// "~", and "\\" on Windows) rather than a search. It applies to type-ahead
// from the listing only: a search box the user opened searches for what is
// typed, "~$report.docx" included. It reports whether it did.
func (f *fileDialog) typedLocationRune(r rune) bool {
	if f.header == nil || f.dir == nil || f.dir.Scheme() != "file" {
		return false
	}
	if r != '/' && r != '~' && (r != '\\' || runtime.GOOS != "windows") {
		return false
	}
	f.showLocationEntry(string(r))
	return true
}

func (f *fileDialog) typedKeyHook(ev *fyne.KeyEvent) {
	if f.originalOnTypedKey != nil {
		f.originalOnTypedKey(ev)
	}
	if f.win == nil || ev == nil {
		return
	}
	if !f.ownsKeyboard() {
		f.overlayKey(ev, true)
		return
	}

	// This canvas-level hook only fires when nothing is focused (on desktop
	// keyDownHook normally prevents that). When the file list holds focus
	// the key is delivered to it directly and routed back via OnReturn
	// instead. Don't interfere with focused text inputs/forms (e.g. the New
	// Folder or rename entry).
	if f.focusCanvas().Focused() != nil {
		return
	}

	if ev.Name == fyne.KeyReturn || ev.Name == fyne.KeyEnter {
		f.confirmFromKeyboard()
		return
	}
	f.handleViewKey(ev)
}

// confirmFromKeyboard emulates a press of the dialog's confirm (OK) button in
// response to Return/Enter. In folder mode a single selected directory is
// navigated into; otherwise the current selection is opened (or, in save mode,
// the typed name is used).
func (f *fileDialog) confirmFromKeyboard() {
	if f.win == nil {
		return
	}

	if f.isFolderMode() {
		if len(f.selected) != 1 {
			return
		}
		for _, u := range f.selected {
			if e := f.fileList.entry(u); e.isDir {
				f.navigateToEntry(e)
			}
		}
		return
	}

	// Return needs a selection even if the button was left enabled.
	if f.isSaveMode() || len(f.selected) > 0 {
		f.confirm()
	}
}

// restoreFocusAfterSearch hands keyboard focus back after Escape cancels a
// type-ahead search, so the user can keep navigating with the arrow keys. If the
// search was started from the sidebar we return there to preserve context;
// otherwise we land on the file list — the dialog's primary navigation area —
// whether the search was started from the list or by clicking the box directly.
// The list/grid preserves its highlight cursor across focus loss, so navigation
// resumes from the same spot. Routing through the active view (rather than the
// exact widget recorded) also keeps focus on screen if the user toggled the
// list/grid view while searching.
func (f *fileDialog) restoreFocusAfterSearch() {
	target := f.searchReturnFocus
	f.searchReturnFocus = nil

	c := f.focusCanvas()
	if c == nil {
		return
	}

	f.returnFocus(c, target, true)
}

// returnFocus gives the keyboard back to back when that is the sidebar or
// the save name (Ctrl+F or Ctrl+L while naming), and otherwise to the file
// view, showing its focus ring when ring is set.
func (f *fileDialog) returnFocus(c fyne.Canvas, back fyne.Focusable, ring bool) {
	if back != nil && (f.sidebar != nil && back == fyne.Focusable(f.sidebar.list) ||
		f.saveName != nil && back == fyne.Focusable(f.saveName)) {
		c.Focus(back)
		return
	}
	if f.fileList == nil {
		return
	}
	if ring {
		f.fileList.setFocusVisible(true)
	}
	f.fileList.focusActiveView(c)
}

// focusFileList gives keyboard focus to the active file list view and moves its
// highlight cursor to id, so a pointer selection transitions seamlessly into
// keyboard navigation without an explicit Tab.
func (f *fileDialog) focusFileList(id int) {
	if f.fileList == nil {
		return
	}
	if c := f.focusCanvas(); c != nil {
		f.fileList.focusForKeyboardNav(c, id)
	}
}

// focusCanvas returns the canvas that owns the dialog's widgets. The modal
// popup is created on the parent canvas, so the two reference the same object;
// we prefer the popup's reference and fall back to the parent.
func (f *fileDialog) focusCanvas() fyne.Canvas {
	if f.win != nil {
		return f.win.Canvas
	}
	if f.parent != nil {
		return f.parent.Canvas()
	}
	return nil
}

// Internal Logic

func (f *fileDialog) makeUI() fyne.CanvasObject {
	// Init sub-components
	f.tips = newTooltips()
	f.sidebar = newSidebar(f)
	f.fileList = newFileList(f)

	f.fileList.sortOrder, f.fileList.foldersFirst = f.sortOrder, f.foldersFirst
	f.fileList.setView(f.view)
	f.fileList.setZoom(f.zoomScale())

	f.footerRow = f.makeFooter()

	// Search
	f.searchEntry = newDialogEntry()
	f.searchEntry.clearOnEscape = true
	f.searchEntry.OnChanged = func(s string) {
		if f.header != nil {
			f.fileList.setSearchHint(f.header.searchFocused && s != "")
			f.header.syncSearch()
		}
		if f.suppressSearch {
			return
		}
		f.DismissMenu()
		f.fileList.setFilter(s)
		f.pruneSelectionToVisible()
		f.updateFooter() // "3 of 15 items"
		f.updateContentState()
	}
	// Escape cancels the search: clearing the text resets the filter, then we
	// hand focus back to the file list (or the sidebar, if search started there)
	// so arrow-key navigation, type-to-search and Enter-to-open all keep working.
	f.searchEntry.onEscape = f.escapeFromSearch
	f.searchEntry.OnSubmitted = f.submitSearch
	f.searchEntry.onKey = f.searchKey
	f.searchEntry.onShortcut = f.handleShortcut

	f.header = f.newHeader()
	f.updateNavButtons()

	zoomOverlay := newZoomScrollOverlay(func(steps int) {
		f.adjustZoom(steps)
	})

	f.contentState = newContentState(f, f.tips)
	f.banner = newErrorBanner(f, f.tips, f.keepingFocus(f.hideBanner))
	f.bannerBox = container.NewPadded(f.banner)
	f.bannerBox.Hide()
	f.listHeader = newListHeader(func() FileSortOrder { return f.sortOrder }, f.sortFromHeader)
	f.syncListHeader()
	f.contentArea = container.NewBorder(
		container.NewVBox(f.bannerBox, f.listHeader), nil, nil, nil,
		container.NewStack(f.fileList.content, f.contentState, zoomOverlay),
	)

	prefs := fyne.CurrentApp().Preferences()
	f.split = newSidebarSplit(f.sidebar.list, f.contentArea,
		float32(prefs.FloatWithFallback(sidebarWidthKey, defaultSidebarWidth)),
		func(w float32) { prefs.SetFloat(sidebarWidthKey, float64(w)) })

	pad := theme.Padding()
	headerBox := container.NewVBox(
		container.New(layout.NewCustomPaddedLayout(0, pad, 0, 0), f.header.box),
		widget.NewSeparator(),
	)
	footerBox := container.NewVBox(
		widget.NewSeparator(),
		container.New(layout.NewCustomPaddedLayout(pad, 0, 0, 0), f.footerRow),
	)
	// Explicit object order keeps Tab moving as the eye does: header,
	// sidebar, files, footer.
	main := container.New(layout.NewBorderLayout(headerBox, footerBox, nil, nil), headerBox, f.split.box, footerBox)

	// Wrap in a custom layout that detects resize; tooltips draw on top. A
	// click on chrome that cannot take focus lands on the backstop beneath,
	// which hands the keyboard back to the file view.
	var root *fyne.Container
	root = container.New(&resizeLayout{
		internal: layout.NewStackLayout(),
		onResize: func() {
			f.DismissMenu()
			f.header.setTier(layoutTierFor(root.Size().Width, f.header.tier))
			f.header.fit()
			f.header.updateSearchPlaceholder()
			f.tips.reposition()
			if f.fileList != nil {
				f.fileList.onResize()
			}
		},
		externalSize: func() fyne.Size {
			if f.parent == nil || f.parent.Canvas() == nil {
				return fyne.Size{}
			}
			return f.parent.Canvas().Size()
		},
	}, newTapBackstop(f.ensureFocus), main, f.tips.layer)
	f.tips.root = root
	f.updateFooter()
	return root
}

type resizeLayout struct {
	internal fyne.Layout
	onResize func()

	externalSize     func() fyne.Size
	lastSize         fyne.Size
	lastExternalSize fyne.Size
	lastFired        time.Time
	timer            *time.Timer
}

func (r *resizeLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	r.internal.Layout(objects, size)

	// Only react to real size changes (layouts can run for other reasons).
	changed := false
	if sizeChanged(size, r.lastSize) {
		r.lastSize = size
		changed = true
	}
	if r.externalSize != nil {
		if external := r.externalSize(); sizeChanged(external, r.lastExternalSize) {
			r.lastExternalSize = external
			changed = true
		}
	}
	if changed {
		r.scheduleResize()
	}
}

// sizeChanged reports whether a and b differ by half a pixel or more.
func sizeChanged(a, b fyne.Size) bool {
	return abs32(a.Width-b.Width) >= 0.5 || abs32(a.Height-b.Height) >= 0.5
}

func (r *resizeLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return r.internal.MinSize(objects)
}

// scheduleResize runs onResize after the layout, coalescing bursts during a
// window resize. It is deferred because changing the UI during layout can
// panic in the refyne driver.
func (r *resizeLayout) scheduleResize() {
	const minInterval = 60 * time.Millisecond

	elapsed := time.Since(r.lastFired)
	if elapsed >= minInterval {
		r.lastFired = time.Now()
		fyne.Do(r.onResize)
		return
	}

	delay := minInterval - elapsed
	if r.timer == nil {
		r.timer = time.AfterFunc(delay, func() {
			fyne.Do(func() {
				r.timer = nil
				r.lastFired = time.Now()
				r.onResize()
			})
		})
		return
	}
	r.timer.Reset(delay)
}

// setShowHidden toggles hidden files, remembers the choice and reloads the
// current folder, keeping the selection, cursor, scroll and search.
func (f *fileDialog) setShowHidden(show bool) {
	f.showHidden = show
	fyne.CurrentApp().Preferences().SetBool(showHiddenKey, show)
	f.reload()
}

// setSortOrder orders the listing by field and direction, remembers the
// choice, and updates the toolbar. Every sort control should call this.
func (f *fileDialog) setSortOrder(field sortField, ascending bool) {
	f.sortOrder = sortOrderFor(field, ascending)
	fyne.CurrentApp().Preferences().SetInt(sortOrderKey, int(f.sortOrder))
	if f.fileList != nil {
		f.fileList.setSortOrder(field, ascending)
	}
	if f.header != nil {
		f.header.syncSort()
	}
	if f.listHeader != nil {
		f.listHeader.Refresh()
	}
}

// sortFromHeader applies a click on a column title. The click took keyboard
// focus away from the listing (header cells are not focusable), so it is
// handed back to keep the arrow keys and shortcuts working.
func (f *fileDialog) sortFromHeader(field sortField, ascending bool) {
	f.setSortOrder(field, ascending)
	if c := f.focusCanvas(); c != nil && f.fileList != nil {
		f.fileList.focusActiveView(c)
	}
}

// syncListHeader shows the column header in list view, unless an error
// replaces the listing.
func (f *fileDialog) syncListHeader() {
	if f.listHeader == nil {
		return
	}
	if f.view != GridView && f.lastLoadErr == nil {
		f.listHeader.Show()
	} else {
		f.listHeader.Hide()
	}
}

// setFoldersFirst groups folders before files (or mixes them) and remembers
// the choice.
func (f *fileDialog) setFoldersFirst(on bool) {
	f.foldersFirst = on
	fyne.CurrentApp().Preferences().SetBool(foldersFirstKey, on)
	if f.fileList != nil {
		f.fileList.setFoldersFirst(on)
	}
}

// handleConfirmTapped runs the confirm button: Choose Folder, Save (see
// handleSaveTapped) or Open. Open enters a single selected folder;
// otherwise it opens the selected files in display order, leaving out
// folders and packages. If a file cannot be opened the dialog stays, explains why, and
// the callback is not called.
func (f *fileDialog) handleConfirmTapped() {
	switch {
	case f.isFolderMode():
		if sel := f.selectionInOrder(); len(sel) == 1 {
			if e := f.fileList.entry(sel[0]); e.isDir {
				f.chooseFolder(e.uri)
				return
			}
		}
		if f.dir != nil {
			f.finishFolder(f.dir)
		}
		return
	case f.isSaveMode():
		f.handleSaveTapped()
		return
	}

	sel := f.selectionInOrder()
	if len(sel) == 1 {
		// A folder is opened, never handed to the callback as a file.
		if e := f.fileList.entry(sel[0]); e.isDir {
			f.navigateToEntry(e)
			return
		}
	}
	f.openFiles(sel)
}

// openFiles hands the files among sel to the callback and closes the
// dialog. Folders and packages are left out; if a file cannot be opened the
// dialog stays and explains why.
func (f *fileDialog) openFiles(sel []fyne.URI) {
	readers := make([]fyne.URIReadCloser, 0, len(sel))
	var pkg *fileEntry
	for _, u := range sel {
		e := f.fileList.entry(u)
		if e.isDir {
			continue
		}
		if e.isPackage {
			// A package is a folder on disk: there is no file to hand over.
			// It is left out like a folder, and explained when nothing else
			// was picked.
			if pkg == nil {
				pkg = e
			}
			continue
		}
		r, err := fsReader(u)
		if err != nil {
			for _, open := range readers {
				_ = open.Close()
			}
			f.showBanner(cantOpenText(u.Name(), friendlyFileError(err)), nil)
			return
		}
		readers = append(readers, r)
	}
	if len(readers) == 0 {
		if pkg != nil {
			f.showBanner(fmt.Sprintf(lang.L("“%s” is a package. Use Show Package Contents to choose a file inside it."), pkg.name), nil)
		}
		return
	}
	f.rememberFolder(f.dir)
	f.finish(func() {
		if f.callback != nil {
			f.callback(readers, nil)
		}
	})
}

// handleSaveTapped saves under the typed name, after asking before replacing
// a file. A name that is a folder (or a folder picked in the listing) opens
// it instead. A failure is shown beside the name and in the banner; the
// dialog stays open and the callback is not called, so it only ever
// receives a writer or, on cancel, nothing.
func (f *fileDialog) handleSaveTapped() {
	if f.saveName == nil {
		return
	}
	if e := f.selectedFolderToOpen(); e != nil {
		f.navigateToEntry(e)
		return
	}
	shown := f.shownSaveCheck
	if c := f.checkSaveName(f.saveName.Text); c.empty || c.err != nil ||
		c.folder != shown.folder || c.replaces != shown.replaces {
		// Checked afresh on disk, and not what the footer said (it may
		// show an older answer, from a folder watch reload): show the
		// answer, and let the user press again knowing what it does.
		f.updateFooter()
		return
	}

	target, err := f.saveTargetURI(f.saveName.Text)
	if err != nil {
		f.showSaveError(f.saveName.Text, err)
		return
	}
	if canList, _ := fsCanList(target); canList {
		if l, lErr := fsLister(target); lErr == nil {
			f.openTypedFolder(l)
			return
		}
	}
	if shown.folder && f.listedFolderGone(shown.base) {
		// The button said Open, but the folder has gone: never create a
		// file in its place. The reload shows what is there now.
		f.reload()
		return
	}

	exists, err := fsExists(target)
	if err != nil {
		f.showSaveError(target.Name(), err)
		return
	}
	if exists {
		confirm := f.confirmOverwrite
		if confirm == nil {
			confirm = f.confirmOverwriteDialog
		}
		confirm(target, func(ok bool) {
			if !ok {
				f.focusSaveName()
				return
			}
			f.createSaveWriter(target)
		})
		return
	}

	f.createSaveWriter(target)
}

// listedFolderGone reports whether the listed folder that name matched no
// longer exists. A folder that is still there but was matched ignoring case
// (a case-sensitive volume on macOS) is not gone: the name is a new file.
func (f *fileDialog) listedFolderGone(name string) bool {
	e := f.listedEntry(name)
	if e == nil || !e.isDir {
		return false
	}
	ok, err := fsExists(e.uri)
	return err == nil && !ok
}

// openTypedFolder enters the folder typed in the name field and puts the
// last file name back, ready to save there. Only its name comes back: a
// folder typed with it ("drafts/report.txt") was relative to the folder
// just left.
func (f *fileDialog) openTypedFolder(dir fyne.ListableURI) {
	f.navigateTo(dir, loadRequest{onCommitted: f.revealSaveName})
	_, base := splitTypedName(unquotePath(f.lastSaveName), runtime.GOOS)
	// Trimmed, as Save would read it: the field shows the name it saves.
	f.saveName.SetText(strings.TrimSpace(base))
	f.focusSaveName()
}

// focusSaveName gives the name field the keyboard with the stem selected.
func (f *fileDialog) focusSaveName() {
	if !f.shown || f.saveName == nil {
		return
	}
	if c := f.focusCanvas(); c != nil {
		c.Focus(f.saveName)
	}
	selectStem(&f.saveName.Entry)
}

// showSaveError reports a failed save beside the name field and in the
// banner.
func (f *fileDialog) showSaveError(name string, err error) {
	f.saveErr = friendlyFileError(err)
	f.updateFooter()
	f.showBanner(fmt.Sprintf(lang.L("Can’t save “%s”: %s"), name, f.saveErr), nil)
}

func (f *fileDialog) createSaveWriter(target fyne.URI) {
	writer, err := fsWriter(target)
	if err != nil {
		f.showSaveError(target.Name(), err)
		return
	}
	f.rememberFolder(parentOf(target))
	f.finish(func() {
		if f.saveCallback != nil {
			f.saveCallback(writer, nil)
		}
	})
}

// confirmOverwriteDialog asks before Save replaces an existing file.
func (f *fileDialog) confirmOverwriteDialog(target fyne.URI, confirm func(bool)) {
	where := ""
	if parent := parentOf(target); parent != nil {
		where = folderName(parent)
	}
	msg := widget.NewLabel(fmt.Sprintf(lang.L("“%s” already exists in “%s”. Replacing it will overwrite its contents."), target.Name(), where))
	msg.Wrapping = fyne.TextWrapWord

	var d *dialog.CustomDialog
	replace := false
	cancel := newOverlayButton(lang.L("Cancel"), widget.MediumImportance, func() { d.Hide() })
	ok := newOverlayButton(lang.L("Replace"), widget.DangerImportance, func() {
		replace = true
		d.Hide()
	})
	// Narrower than the parent, so the message wraps rather than overflows.
	width := min(replaceDialogWidth, f.focusCanvas().Size().Width-4*theme.Padding())
	// The keyboard starts on the safe choice: Return keeps the file, Tab
	// reaches Replace, Escape cancels.
	d = f.showOverlay(lang.L("Replace File?"), msg, width, cancel, func() { confirm(replace) }, cancel, ok)
}

// replaceDialogWidth fits the Replace File? message on two lines for most
// names.
const replaceDialogWidth float32 = 440

// selectionChanged updates everything that follows the selection: the save
// name, the footer and the views' selection highlight.
func (f *fileDialog) selectionChanged() {
	// The user chose this selection: typing must not take it away again,
	// nor a reveal still waiting for a listing.
	f.revealedSaveKey, f.saveNameEdited = "", false
	f.updateSaveNameFromSelection()
	f.updateFooter()
	f.fileList.refreshSelection()
}

// updateSaveNameFromSelection follows a selection made in a save dialog's
// listing: a selected file lends its name. A folder does not replace the
// typed name (the confirm button then opens it), except after a typed
// folder prefix ("nested/" + Projects is "nested/Projects").
func (f *fileDialog) updateSaveNameFromSelection() {
	if !f.isSaveMode() || f.saveName == nil || len(f.selected) == 0 {
		return
	}
	f.nameActive = false
	sel := f.selectionInOrder()
	if len(sel) == 0 {
		return
	}
	e := f.fileList.entry(sel[0])
	current := f.saveName.Text
	if e.isDir {
		if dir, _ := splitTypedName(current, runtime.GOOS); dir == "" || dir != current {
			return
		}
	}
	f.saveName.SetText(mergeSaveSelectionName(current, e.name))
	// SetText keeps the old selection range, which would mark an arbitrary
	// part of the new name when Tab brings the keyboard back.
	selectStem(&f.saveName.Entry)
}

// reconcileSaveName brings the selection back in line with the typed name
// after a reload: a file revealed for an older name is let go, and the file
// the name would replace is revealed, but never in place of a selection the
// user made.
func (f *fileDialog) reconcileSaveName() {
	if len(f.selected) == 0 || f.revealedSaveKey != "" || f.saveNameEdited {
		f.revealSaveName()
	}
}

// revealSaveName selects and scrolls to the file the save name would
// replace, if it is in the folder, so the overwrite is visible before Save
// (as GTK does). It follows the name as it is typed: a file it selected is
// deselected again once the name no longer matches. The name itself is left
// as typed.
func (f *fileDialog) revealSaveName() {
	if f.saveName == nil || f.fileList == nil {
		return
	}
	if f.pendingDir != nil {
		// The listing shown is about to be replaced: reveal once it is.
		f.saveNameEdited = true
		return
	}
	f.saveNameEdited = false
	revealed := f.revealedSaveKey
	f.revealedSaveKey = ""
	name := unquotePath(f.saveName.Text)
	if name != "" && !strings.ContainsAny(name, `/\`) {
		if e := f.listedEntry(name); e != nil && !e.isDir {
			if _, ok := f.selected[e.key]; ok && len(f.selected) == 1 {
				if revealed == e.key {
					f.revealedSaveKey = e.key
				}
				return // already selected, perhaps by the user
			}
			f.revealChild(e.key) // only if the search shows it
			if _, ok := f.selected[e.key]; ok {
				f.revealedSaveKey = e.key
				f.updateFooter()
				return
			}
			// Hidden by the search: let go of a file revealed earlier.
		}
	}
	if _, ok := f.selected[revealed]; ok && len(f.selected) == 1 {
		f.clearSelection()
	}
}

func mergeSaveSelectionName(current, selected string) string {
	if strings.TrimSpace(selected) == "" {
		return current
	}
	if strings.HasSuffix(current, "/") || strings.HasSuffix(current, "\\") {
		return current + selected
	}
	return selected
}

// saveTargetURI resolves the typed save name against the current folder; it
// may be a relative or absolute path, or start with "~".
func (f *fileDialog) saveTargetURI(input string) (fyne.URI, error) {
	if f.dir == nil {
		return nil, errors.New("no target directory selected")
	}
	if strings.TrimSpace(input) == "" {
		return nil, errors.New("file name cannot be empty")
	}
	return resolveTypedPath(f.dir, input)
}

// rememberedFolder is the folder last confirmed in a dialog of this kind,
// for the first Show of a dialog the host gave no location. Only local
// folders are remembered; loadRequest.fallback covers one that has gone.
func (f *fileDialog) rememberedFolder() fyne.URI {
	if f.forgetLocation || f.locationExplicit || f.listed {
		return nil
	}
	last := fyne.CurrentApp().Preferences().String(f.lastFolderKey())
	if last == "" {
		return nil
	}
	u, err := storage.ParseURI(last)
	if err != nil || u.Scheme() != "file" || f.dir != nil && storage.EqualURI(u, f.dir) {
		return nil
	}
	return u
}

// rememberFolder records dir as the folder to start in next time.
func (f *fileDialog) rememberFolder(dir fyne.URI) {
	if f.forgetLocation || dir == nil || dir.Scheme() != "file" {
		return
	}
	fyne.CurrentApp().Preferences().SetString(f.lastFolderKey(), dir.String())
}

func (f *fileDialog) lastFolderKey() string {
	switch {
	case f.isFolderMode():
		return lastFolderKey + "folder"
	case f.isSaveMode():
		return lastFolderKey + "save"
	}
	return lastFolderKey + "open"
}

func (f *fileDialog) loadPrefs() {
	prefs := fyne.CurrentApp().Preferences()
	f.showHidden = prefs.Bool(showHiddenKey)

	// Explicit fallbacks: Int returns 0 for a missing key, which would start a
	// fresh install at the smallest zoom (index 0, 0.75x) instead of 1.0x.
	view := ViewLayout(prefs.IntWithFallback(viewLayoutKey, int(GridView)))
	if view != GridView && view != ListView {
		view = GridView
	}
	f.view = view

	f.zoomLevel = clampZoomLevelIndex(prefs.IntWithFallback(zoomLevelKey, defaultZoomLevelIndex))

	f.sortOrder = FileSortOrder(prefs.IntWithFallback(sortOrderKey, int(SortNameAsc)))
	if !f.sortOrder.valid() {
		f.sortOrder = SortNameAsc
	}
	f.foldersFirst = prefs.BoolWithFallback(foldersFirstKey, true)
}

// Helpers

func effectiveStartingDir() fyne.ListableURI {
	// Try home dir
	dir, err := os.UserHomeDir()
	if err == nil {
		lister, err := storage.ListerForURI(storage.NewFileURI(dir))
		if err == nil {
			return lister
		}
	}
	// Root
	lister, _ := storage.ListerForURI(storage.NewFileURI("/"))
	return lister
}
