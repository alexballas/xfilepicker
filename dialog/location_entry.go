package dialog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/widget"
)

// dialogEntry is a text field of the dialog (the location entry, the save
// name and the search box): Escape goes to the dialog instead of being
// ignored, and the dialog's commands (Ctrl+L, Alt+arrows, F5...) work while
// typing; text editing keys and shortcuts (copy, paste, word movement) stay
// with the field.
type dialogEntry struct {
	widget.Entry

	// clearOnEscape empties the field before onEscape runs, so the search
	// box's OnChanged resets the filter when Escape cancels a search.
	clearOnEscape bool
	onEscape      func()
	onFocusGained func()
	onFocusLost   func()
	onShortcut    func(fyne.Shortcut) bool
	// onKey may take a key the field has no use for; it reports whether it did.
	onKey func(*fyne.KeyEvent) bool
}

func newDialogEntry() *dialogEntry {
	e := &dialogEntry{}
	e.ExtendBaseWidget(e)
	return e
}

func (e *dialogEntry) TypedKey(key *fyne.KeyEvent) {
	if key.Name == fyne.KeyEscape && (e.clearOnEscape || e.onEscape != nil) {
		if e.clearOnEscape {
			e.SetText("")
		}
		if e.onEscape != nil {
			e.onEscape()
		}
		return
	}
	if e.onKey != nil && e.onKey(key) {
		return
	}
	e.Entry.TypedKey(key)
}

func (e *dialogEntry) FocusGained() {
	e.Entry.FocusGained()
	if e.onFocusGained != nil {
		e.onFocusGained()
	}
}

func (e *dialogEntry) FocusLost() {
	e.Entry.FocusLost()
	if e.onFocusLost != nil {
		e.onFocusLost()
	}
}

func (e *dialogEntry) TypedShortcut(s fyne.Shortcut) {
	if e.onShortcut != nil && e.onShortcut(s) {
		return
	}
	e.Entry.TypedShortcut(s)
}

// locationProbe is what submitLocation found at the typed path.
type locationProbe struct {
	isDir bool
	// filteredOut is set for a file the file type filter does not show.
	filteredOut bool
	err         error
}

// errSpecialFile is a typed path to something that is neither a file nor a
// folder (a FIFO, a device).
var errSpecialFile = errors.New("not a regular file")

// probeLocation checks u off the UI thread; filter is the dialog's active
// file type filter, or nil.
func probeLocation(u fyne.URI, filter storage.FileFilter) locationProbe {
	var p locationProbe
	asked := u // what the filter is asked about
	switch {
	case u.Scheme() == "file":
		info, err := os.Stat(osPath(u))
		switch {
		case err != nil:
			return locationProbe{err: err}
		case info.Mode()&(fs.ModeNamedPipe|fs.ModeDevice|fs.ModeCharDevice|fs.ModeSocket) != 0:
			// A FIFO or device: opening it could block the dialog. An
			// irregular file (a Windows cloud placeholder) opens fine.
			return locationProbe{err: errSpecialFile}
		}
		p.isDir = info.IsDir()
		if !p.isDir && filter != nil {
			// As the listing asks it, so a file shown is never refused
			// (network shares answer with the type sniffed here).
			asked = filterURI(entryFromURI(u))
		}
	default:
		if ok, _ := fsCanList(u); ok {
			return locationProbe{isDir: true}
		}
		if ok, err := fsExists(u); err != nil || !ok {
			if err == nil {
				err = fs.ErrNotExist
			}
			return locationProbe{err: err}
		}
	}
	p.filteredOut = !p.isDir && filter != nil && !filter.Matches(asked)
	return p
}

// showLocationEntry turns the path bar into the location entry. prefill is
// what the user typed to get here ("/" or "~"); without it the entry starts
// with the current folder's path, selected, so typing replaces it and End
// edits it.
func (f *fileDialog) showLocationEntry(prefill string) {
	if f.header == nil || f.win == nil {
		return
	}
	f.DismissMenu()
	e := f.header.location
	f.tips.hideCallout()
	f.header.setLocationActive(true)

	text := prefill
	if text == "" {
		text = editablePath(f.dir)
	}
	e.SetText(text)
	e.CursorRow, e.CursorColumn = 0, len([]rune(text))
	if c := f.focusCanvas(); c != nil {
		if focused := c.Focused(); focused != fyne.Focusable(e) {
			f.locationReturnFocus = focused
		}
		c.Focus(e)
	}
	if prefill == "" {
		e.TypedShortcut(&fyne.ShortcutSelectAll{})
	}
	e.Refresh()
}

// hideLocationEntry puts the path bar back. When the entry had the keyboard,
// it goes back to the save name or the sidebar if one of them had it before
// the entry opened, and otherwise to the file view.
func (f *fileDialog) hideLocationEntry() {
	if f.header == nil || !f.header.locationActive {
		return
	}
	back := f.locationReturnFocus
	f.locationReturnFocus = nil
	f.locationGen++ // a probe still running no longer applies
	f.header.setLocationActive(false)
	f.tips.hideCallout()
	c := f.focusCanvas()
	if c == nil || c.Focused() != f.header.location {
		return
	}
	f.returnFocus(c, back, false)
}

// locationFocusLost puts the path bar back once the keyboard has moved
// elsewhere. The check waits for the focus change to finish: switching to
// another window also reports FocusLost, but leaves the entry focused, and
// the user may be fetching a path to paste.
func (f *fileDialog) locationFocusLost() {
	fyne.Do(func() {
		if c := f.focusCanvas(); c != nil && c.Focused() == f.header.location {
			return
		}
		f.hideLocationEntry()
	})
}

// submitLocation goes to the typed path: a folder opens; a file opens its
// folder with the file selected, and then is opened (open mode), named
// (save mode) or just shown (folder mode). A path that does not exist keeps
// the entry open with an error under it.
func (f *fileDialog) submitLocation(text string) {
	f.goToLocation(text, false)
}

// confirmLocation is Ctrl/Cmd+Enter in the location entry: confirm the dialog
// with what was typed, never with the selection left behind. A folder is
// chosen (folder mode) or saved into (save mode); a file is opened or saved
// as; a folder in open mode is only entered.
func (f *fileDialog) confirmLocation(text string) {
	f.goToLocation(text, true)
}

func (f *fileDialog) goToLocation(text string, confirm bool) {
	if strings.TrimSpace(text) == "" {
		f.hideLocationEntry()
		if confirm {
			f.confirm()
		}
		return
	}
	target, err := resolveTypedPath(f.dir, text)
	if err != nil {
		f.showLocationError(err)
		return
	}
	if f.dir != nil && storage.EqualURI(target, f.dir) {
		// The folder on screen (Ctrl+L, Return): keep its selection and
		// scroll position rather than re-entering it.
		f.hideLocationEntry()
		if confirm {
			f.confirmTypedFolder(target)
		}
		return
	}

	f.locationGen++
	gen := f.locationGen
	filter, filterGen := f.activeFilter(), f.filterGen
	if f.isSaveMode() || f.isFolderMode() {
		filter = nil // the filter only limits what can be opened
	}
	finish := func(p locationProbe) {
		if gen != f.locationGen {
			return
		}
		if f.filterGen != filterGen {
			f.goToLocation(text, confirm) // the filter changed: ask again
			return
		}
		f.finishLocation(target, p, confirm, filterGen)
	}
	startAsync(func() {
		p := probeLocation(target, filter)
		fyne.Do(func() { finish(p) })
	})
}

func (f *fileDialog) finishLocation(target fyne.URI, p locationProbe, confirm bool, filterGen int) {
	if p.err != nil {
		f.showLocationError(p.err)
		return
	}
	if p.filteredOut {
		// Opening it would bypass the filter the app asked for; say why
		// nothing happens rather than showing its folder without it.
		f.showLocationCallout(fmt.Sprintf(lang.L("“%s” is not a file type this dialog opens"), target.Name()))
		return
	}
	f.hideLocationEntry()
	if p.isDir {
		if confirm && f.isFolderMode() {
			f.confirmTypedFolder(target)
			return
		}
		req := loadRequest{}
		if confirm && f.isSaveMode() {
			req.onCommitted = f.confirm
		}
		f.navigateTo(target, req)
		f.focusAfterLocation()
		return
	}

	parent := parentOf(target)
	if parent == nil {
		return
	}
	key := target.String()
	req := loadRequest{revealChild: key}
	switch {
	case f.isSaveMode():
		if f.saveName != nil {
			f.saveName.SetText(target.Name())
		}
		if confirm {
			req.onCommitted = f.confirm
		}
	case !f.isFolderMode():
		// Open the file once its folder is shown, with it selected. A hidden
		// file opens too: it was typed, so it is wanted.
		req.onCommitted = func() {
			// The probe checked the filter. If it changed while the folder
			// was read, only a file the listing shows is known to pass.
			if f.filterGen != filterGen && f.fileList.indexOf(key) < 0 {
				f.showBanner(fmt.Sprintf(lang.L("“%s” is not a file type this dialog opens"), target.Name()), nil)
				return
			}
			if f.fileList.indexOf(key) < 0 && f.fileList.entries != nil {
				// Not listed (hidden): the probe found a file, which is all
				// openFiles needs; describing it would read it on this thread.
				f.fileList.entries[key] = newBareEntry(target, false)
			}
			f.openFiles([]fyne.URI{target})
		}
	}
	f.navigateTo(parent, req)
	f.focusAfterLocation()
}

// confirmTypedFolder confirms the dialog in the typed folder dir: a folder
// dialog chooses it, a save dialog saves into it (it is the folder shown).
func (f *fileDialog) confirmTypedFolder(dir fyne.URI) {
	switch {
	case f.isFolderMode():
		f.chooseFolder(dir)
	case f.isSaveMode():
		f.confirm()
	}
}

// focusAfterLocation puts the keyboard where the user carries on after
// going to a typed location: the name field of a save dialog, otherwise
// the file view if nothing has it.
func (f *fileDialog) focusAfterLocation() {
	if f.isSaveMode() {
		f.focusSaveName()
		return
	}
	f.ensureFocus()
}

// showLocationError explains under the entry why the path cannot be opened.
func (f *fileDialog) showLocationError(err error) {
	if f.header == nil || !f.header.locationActive {
		return
	}
	var msg string
	switch {
	case errors.Is(err, fs.ErrNotExist):
		msg = lang.L("No such file or folder")
	case errors.Is(err, errSpecialFile):
		msg = lang.L("Not a regular file")
	default:
		msg = friendlyFSError(err)
	}
	f.showLocationCallout(msg)
}

// showLocationCallout explains msg under the location entry, which stays
// open for the path to be corrected.
func (f *fileDialog) showLocationCallout(msg string) {
	if f.header == nil || !f.header.locationActive {
		return
	}
	f.tips.showCallout(f.header.location, msg)
}
