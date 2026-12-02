package dialog

import (
	"runtime"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/widget"
)

// keyAction is a dialog command that has a keyboard shortcut. The table in
// keyBindings is the single source for dispatch (dispatchShortcut,
// dispatchKey) and for the shortcut hints in tooltips and menus
// (shortcutText, shortcutFor).
type keyAction int

const (
	actBack keyAction = iota
	actForward
	actUp
	actLocation
	actFind
	actToggleHidden
	actRefresh
	actNewFolder
	actGridView
	actListView
	actZoomIn
	actZoomOut
	actZoomReset
	actSelectAll
	actCopy
	actConfirm
)

type keyBinding struct {
	action keyAction
	key    fyne.KeyName
	mods   fyne.KeyModifier
	// viewsOnly bindings act only from the file view, the sidebar and the
	// buttons: a text field keeps the key for editing (Backspace deletes,
	// Ctrl+A selects the text, Ctrl+C copies it).
	viewsOnly bool
}

// keyBindings returns the shortcuts for goos, the first binding of an action
// being the one hints show. They follow the platform's file manager: Alt
// with the arrows elsewhere, Cmd+[ / Cmd+] / Cmd+Up on macOS, where Cmd+H
// hides the app and Finder toggles hidden files with Cmd+Shift+. instead.
//
// refyne delivers any combination with Ctrl, Alt or Super as a shortcut to
// the focused widget's TypedShortcut (see dispatchShortcut); plain and
// Shift-only keys arrive as TypedKey (see dispatchKey).
func keyBindings(goos string) []keyBinding {
	cmd := fyne.KeyModifierControl
	back := keyBinding{actBack, fyne.KeyLeft, fyne.KeyModifierAlt, false}
	forward := keyBinding{actForward, fyne.KeyRight, fyne.KeyModifierAlt, false}
	up := keyBinding{actUp, fyne.KeyUp, fyne.KeyModifierAlt, false}
	hidden := keyBinding{actToggleHidden, fyne.KeyH, cmd, false}
	refresh := []keyBinding{{actRefresh, fyne.KeyF5, 0, false}, {actRefresh, fyne.KeyR, cmd, false}}
	if goos == "darwin" {
		cmd = fyne.KeyModifierSuper
		back = keyBinding{actBack, fyne.KeyLeftBracket, cmd, false}
		forward = keyBinding{actForward, fyne.KeyRightBracket, cmd, false}
		up = keyBinding{actUp, fyne.KeyUp, cmd, false}
		hidden = keyBinding{actToggleHidden, fyne.KeyPeriod, cmd | fyne.KeyModifierShift, false}
		refresh = []keyBinding{{actRefresh, fyne.KeyR, cmd, false}, {actRefresh, fyne.KeyF5, 0, false}}
	}
	bindings := []keyBinding{
		back, forward, up,
		{actUp, fyne.KeyBackspace, 0, true},
		{actLocation, fyne.KeyL, cmd, false},
		{actFind, fyne.KeyF, cmd, false},
		hidden,
	}
	bindings = append(bindings, refresh...)
	return append(bindings,
		keyBinding{actNewFolder, fyne.KeyN, cmd | fyne.KeyModifierShift, false},
		keyBinding{actGridView, fyne.Key1, cmd, false},
		keyBinding{actListView, fyne.Key2, cmd, false},
		// "+" is Shift+= on most layouts; KeyPlus is the keypad's.
		keyBinding{actZoomIn, fyne.KeyEqual, cmd, false},
		keyBinding{actZoomIn, fyne.KeyEqual, cmd | fyne.KeyModifierShift, false},
		keyBinding{actZoomIn, fyne.KeyPlus, cmd, false},
		keyBinding{actZoomOut, fyne.KeyMinus, cmd, false},
		keyBinding{actZoomReset, fyne.Key0, cmd, false},
		keyBinding{actSelectAll, fyne.KeyA, cmd, true},
		keyBinding{actCopy, fyne.KeyC, cmd, true},
		keyBinding{actConfirm, fyne.KeyReturn, cmd, false},
		keyBinding{actConfirm, fyne.KeyEnter, cmd, false},
	)
}

// platformBindings is keyBindings for the running platform.
var platformBindings = keyBindings(runtime.GOOS)

// firstBinding returns the first binding of a, which menus and tooltips show.
func firstBinding(a keyAction) (keyBinding, bool) {
	for _, b := range platformBindings {
		if b.action == a {
			return b, true
		}
	}
	return keyBinding{}, false
}

// shortcutFor returns the shortcut bound to a, for fyne.MenuItem.Shortcut,
// which shows it as a hint.
func shortcutFor(a keyAction) fyne.Shortcut {
	if b, ok := firstBinding(a); ok {
		return &desktop.CustomShortcut{KeyName: b.key, Modifier: b.mods}
	}
	return nil
}

// shortcutText renders a's shortcut for a tooltip: "Alt+←", or "⌘[" on
// macOS.
func shortcutText(a keyAction) string {
	if b, ok := firstBinding(a); ok {
		return formatShortcut(b.key, b.mods, runtime.GOOS)
	}
	return ""
}

func formatShortcut(key fyne.KeyName, mods fyne.KeyModifier, goos string) string {
	names := map[fyne.KeyName]string{
		fyne.KeyLeft: "←", fyne.KeyRight: "→", fyne.KeyUp: "↑", fyne.KeyDown: "↓",
		fyne.KeyLeftBracket: "[", fyne.KeyRightBracket: "]",
		fyne.KeyReturn: "Enter", fyne.KeyEscape: "Esc", fyne.KeyBackspace: "Backspace",
	}
	if goos == "darwin" {
		names[fyne.KeyReturn], names[fyne.KeyBackspace] = "↩", "⌫"
	}
	k, ok := names[key]
	if !ok {
		k = string(key)
	}
	if goos == "darwin" {
		var b strings.Builder
		for _, m := range []struct {
			mod  fyne.KeyModifier
			sign string
		}{{fyne.KeyModifierControl, "⌃"}, {fyne.KeyModifierAlt, "⌥"}, {fyne.KeyModifierShift, "⇧"}, {fyne.KeyModifierSuper, "⌘"}} {
			if mods&m.mod != 0 {
				b.WriteString(m.sign)
			}
		}
		return b.String() + k
	}
	var parts []string
	for _, m := range []struct {
		mod  fyne.KeyModifier
		name string
	}{{fyne.KeyModifierControl, "Ctrl"}, {fyne.KeyModifierAlt, "Alt"}, {fyne.KeyModifierShift, "Shift"}, {fyne.KeyModifierSuper, "Super"}} {
		if mods&m.mod != 0 {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, k), "+")
}

// handleShortcut runs the dialog command bound to s for a text field (the
// search box, the location entry and the save name), leaving the editing
// shortcuts to the field. It reports whether it did.
func (f *fileDialog) handleShortcut(s fyne.Shortcut) bool {
	return f.dispatchShortcut(s, false)
}

// handleViewShortcut runs the command bound to s for the file view, the
// sidebar and the buttons, which also take Ctrl+A and Ctrl+C.
func (f *fileDialog) handleViewShortcut(s fyne.Shortcut) bool {
	return f.dispatchShortcut(s, true)
}

// handleViewKey handles a key typed in the file view, the sidebar or a
// button that the widget itself has no use for: Escape peels one layer off
// the dialog (handleEscape), and plain keys such as F5 and Backspace run
// their commands.
func (f *fileDialog) handleViewKey(ev *fyne.KeyEvent) bool {
	if ev.Name != fyne.KeyBackspace {
		f.searchBackspaced = false
	}
	switch {
	case ev.Name == fyne.KeyEscape:
		f.handleEscape()
		return true
	case ev.Name == fyne.KeyBackspace && f.searchEntry != nil && f.searchEntry.Text != "":
		// Still typing a search (the pointer moved into the results):
		// Backspace edits it rather than leaving the folder.
		r := []rune(f.searchEntry.Text)
		f.searchEntry.SetText(string(r[:len(r)-1]))
		f.searchBackspaced = f.searchEntry.Text == ""
		return true
	case ev.Name == fyne.KeyBackspace && f.searchBackspaced:
		// The search was just emptied: stop there, as the search box does.
		return true
	}
	return f.dispatchKey(ev.Name, currentKeyboardModifiers(), true)
}

// dispatchShortcut matches s, a Ctrl/Alt/Cmd combination (the standard
// Select All and Copy shortcuts included), against the table.
func (f *fileDialog) dispatchShortcut(s fyne.Shortcut, views bool) bool {
	ks, ok := s.(fyne.KeyboardShortcut)
	if !ok {
		return false
	}
	return f.dispatchKey(ks.Key(), ks.Mod(), views)
}

// dispatchKey runs the command bound to key with exactly mods held.
func (f *fileDialog) dispatchKey(key fyne.KeyName, mods fyne.KeyModifier, views bool) bool {
	for _, b := range platformBindings {
		if b.key == key && b.mods == mods && (views || !b.viewsOnly) {
			f.runAction(b.action)
			return true
		}
	}
	return false
}

func (f *fileDialog) runAction(a keyAction) {
	if a == actConfirm && f.header != nil && f.header.locationActive {
		// Confirm what was typed, not the selection behind the entry.
		f.confirmLocation(f.header.location.Text)
		return
	}
	switch a {
	case actLocation, actToggleHidden, actGridView, actListView, actZoomIn, actZoomOut, actZoomReset:
		// These leave a location being typed alone.
	default:
		// Navigating from the location entry leaves what was typed behind:
		// put the path bar back so it shows where the dialog goes.
		f.hideLocationEntry()
	}
	switch a {
	case actBack:
		f.goBack()
	case actForward:
		f.goForward()
	case actUp:
		f.goUp()
	case actLocation:
		f.showLocationEntry("")
	case actFind:
		f.focusSearch()
	case actToggleHidden:
		f.toggleHidden()
	case actRefresh:
		f.reload()
	case actNewFolder:
		f.showNewFolderDialog()
	case actGridView:
		f.SetView(GridView)
	case actListView:
		f.SetView(ListView)
	case actZoomIn:
		f.adjustZoom(1)
	case actZoomOut:
		f.adjustZoom(-1)
	case actZoomReset:
		f.setZoomLevel(defaultZoomLevelIndex)
	case actSelectAll:
		f.SelectAll()
	case actCopy:
		f.copyPaths(f.copyTargets())
	case actConfirm:
		f.confirm()
	}
}

// viewKeyHandler is implemented by the dialog; widgets type-assert their
// picker to it so test doubles need not implement it.
type viewKeyHandler interface {
	handleViewShortcut(fyne.Shortcut) bool
	handleViewKey(*fyne.KeyEvent) bool
}

// forwardShortcut offers s to p's dialog commands.
func forwardShortcut(p any, s fyne.Shortcut) bool {
	h, ok := p.(viewKeyHandler)
	return ok && h.handleViewShortcut(s)
}

// forwardKey offers ev to p's dialog commands.
func forwardKey(p any, ev *fyne.KeyEvent) bool {
	h, ok := p.(viewKeyHandler)
	return ok && h.handleViewKey(ev)
}

// isContextMenuKey reports the keyboard's context menu keys: the Menu key
// and Shift+F10.
func isContextMenuKey(name fyne.KeyName, mods fyne.KeyModifier) bool {
	return name == desktop.KeyMenu || name == fyne.KeyF10 && mods == fyne.KeyModifierShift
}

// handleEscape peels one layer off the dialog per press: an open menu or
// tooltip, then a location being typed, then the search (its text first,
// then the keyboard leaves the empty box), and finally the dialog itself.
func (f *fileDialog) handleEscape() {
	var focused fyne.Focusable
	if c := f.focusCanvas(); c != nil {
		focused = c.Focused()
	}
	f.escape(f.searchEntry != nil && focused == fyne.Focusable(f.searchEntry))
}

// escapeFromSearch is Escape typed in the search box, which has already
// cleared its text: one press both ends the search and leaves the box.
func (f *fileDialog) escapeFromSearch() {
	f.tips.hide()
	f.escape(true)
}

// escape is handleEscape; searching tells whether the key came from the
// search box.
func (f *fileDialog) escape(searching bool) {
	switch {
	case f.activeMenu != nil:
		f.DismissMenu()
	case f.tips.tipVisible():
		f.tips.hide()
	case f.header != nil && f.header.locationActive:
		f.hideLocationEntry()
	case f.searchEntry != nil && f.searchEntry.Text != "":
		// Clearing the text resets the filter. From the results the keyboard
		// stays where it is; from the box it goes back to the listing.
		f.searchEntry.SetText("")
		if searching {
			f.restoreFocusAfterSearch()
		}
	case searching:
		f.restoreFocusAfterSearch()
	default:
		f.cancel()
	}
}

// cancel closes the dialog without a choice, as the Cancel button does.
func (f *fileDialog) cancel() {
	f.finish(func() {
		switch {
		case f.isFolderMode():
			if f.folderCallback != nil {
				f.folderCallback(nil, nil)
			}
		case f.isSaveMode():
			if f.saveCallback != nil {
				f.saveCallback(nil, nil)
			}
		case f.callback != nil:
			f.callback(nil, nil)
		}
	})
}

// confirm presses the confirm button (Open, Save or Choose Folder) when it is
// enabled. Unlike Return, which enters a selected folder, it also chooses
// one in a folder dialog.
func (f *fileDialog) confirm() {
	if f.open != nil && !f.open.Disabled() {
		f.open.OnTapped()
	}
}

// focusSearch gives the search box the keyboard with its text selected, so
// typing replaces the query (Ctrl+F).
func (f *fileDialog) focusSearch() {
	c := f.focusCanvas()
	if f.header == nil || c == nil {
		return
	}
	if focused := c.Focused(); focused != fyne.Focusable(f.searchEntry) {
		f.searchReturnFocus = focused
	}
	f.header.openSearch()
	f.searchEntry.TypedShortcut(&fyne.ShortcutSelectAll{})
}

// toggleHidden shows or hides hidden files from the keyboard. The listing
// may not change (a folder without hidden files), so a brief note confirms
// the new state.
func (f *fileDialog) toggleHidden() {
	f.setShowHidden(!f.showHidden)
	msg := lang.L("Hidden files hidden")
	if f.showHidden {
		msg = lang.L("Hidden files shown")
	}
	if f.contentArea != nil {
		f.tips.flash(f.contentArea, msg)
	}
}

// focusInitial puts the keyboard where the user starts: the name field of a
// save dialog, with the name's stem selected so typing replaces it and keeps
// the extension; otherwise the file view (its cursor on the first item, with
// nothing selected, so the first arrow key picks it).
func (f *fileDialog) focusInitial() {
	c := f.focusCanvas()
	if c == nil || f.fileList == nil {
		return
	}
	if f.saveName != nil {
		f.focusSaveName()
		return
	}
	f.fileList.focusActiveView(c)
}

// keyDownHook runs before refyne dispatches a key pressed while nothing in
// the window has focus (after a click on a scroll bar, a label or other
// chrome that cannot take it). It hands the keyboard to the file view
// first, so the key and any shortcut it forms reach the view and its
// TypedKey/TypedShortcut handling, exactly as if the view had kept focus.
// Unlike canvas.AddShortcut, which cannot be undone without deleting a host
// app shortcut of the same name, the hook is restored on Hide.
func (f *fileDialog) keyDownHook(ev *fyne.KeyEvent) {
	if f.originalOnKeyDown != nil {
		f.originalOnKeyDown(ev)
	}
	if ev == nil || ev.Name == fyne.KeyTab {
		return // Tab keeps moving through the controls in order.
	}
	if !f.ownsKeyboard() {
		// The key then goes to the overlay's control (see overlayKey).
		f.overlayKey(ev, false)
		return
	}
	f.ensureFocus()
}

// handleTextKey handles a key typed in a text field that the field has no
// use for, such as F5.
func (f *fileDialog) handleTextKey(ev *fyne.KeyEvent) bool {
	return f.dispatchKey(ev.Name, currentKeyboardModifiers(), false)
}

// keyRouter is the dialog's keyboard handling for focusable controls that
// are not text fields (see tipButton).
type keyRouter interface {
	viewKeyHandler
	appendRuneToSearch(rune)
}

// newFooterButton is a footer button (Open, Save, Cancel) that passes the
// keys it has no use for to the dialog.
func (f *fileDialog) newFooterButton(text string, importance widget.Importance, tapped func()) *tipButton {
	return newKeyButton(text, importance, f, f.tips, tapped)
}

// newKeyButton is a text button that Return presses and that passes the
// keys it has no use for to keys (Escape, shortcuts, type-to-search).
func newKeyButton(text string, importance widget.Importance, keys keyRouter, tips *tooltips, tapped func()) *tipButton {
	b := newTipButton(nil, "", "", tips, tapped)
	b.Text = text
	b.Importance = importance
	b.keys = keys
	return b
}
