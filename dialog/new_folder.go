package dialog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/dialog"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/widget"
)

// newFolderDialogWidth gives the name room beyond the buttons' width.
const newFolderDialogWidth float32 = 380

// showNewFolderDialog asks for a folder name, checking it as it is typed,
// and creates the folder in the current one. A save or folder dialog then
// enters the new folder (it is where the user wants to save or what they
// want to choose); an open dialog selects it.
func (f *fileDialog) showNewFolderDialog() {
	if f.dir == nil || f.parent == nil {
		return
	}
	f.DismissMenu()

	entry := newDialogEntry()
	entry.SetPlaceHolder(lang.L("Folder Name"))
	entry.SetText(uniqueName(lang.L("New Folder"), func(n string) bool { return f.listedEntry(n) != nil }))
	// The note always takes its line, so the dialog does not grow when a
	// problem appears.
	note := widget.NewLabel("")
	note.Importance = widget.DangerImportance
	note.Truncation = fyne.TextTruncateEllipsis
	var d *dialog.CustomDialog
	create := newOverlayButton(lang.L("Create"), widget.HighImportance, nil)
	cancel := newOverlayButton(lang.L("Cancel"), widget.MediumImportance, func() { d.Hide() })

	check := func() {
		problem, ok := f.checkNewFolderName(entry.Text)
		note.SetText(problem)
		setEnabled(create, ok)
	}
	create.OnTapped = func() {
		if create.Disabled() {
			return
		}
		name := newFolderName(entry.Text, runtime.GOOS)
		u, err := f.createFolder(name)
		if err != nil {
			if errors.Is(err, fs.ErrExist) {
				note.SetText(fmt.Sprintf(lang.L("“%s” already exists"), name))
			} else {
				note.SetText(friendlyFileError(err))
			}
			create.Disable()
			return
		}
		d.Hide()
		f.enterNewFolder(u)
	}
	entry.OnChanged = func(string) { check() }
	entry.OnSubmitted = func(string) { create.OnTapped() }
	check()

	d = f.showOverlay(lang.L("New Folder"), container.NewVBox(entry, note), newFolderDialogWidth, entry,
		// The field held the keyboard, and a button that opened the dialog
		// had cleared the picker's focus: hand it back to the listing.
		f.ensureFocus, cancel, create)
	entry.onEscape = d.Hide
	entry.TypedShortcut(&fyne.ShortcutSelectAll{})
}

// overlayButton is a button of a dialog the picker opens over itself (New
// Folder, Replace File?). refyne's dialogs have no keyboard handling of
// their own, so it presses with Return as well as Space, and Escape closes
// its dialog.
type overlayButton struct {
	widget.Button
	onEscape func()
}

func newOverlayButton(text string, importance widget.Importance, tapped func()) *overlayButton {
	b := &overlayButton{}
	b.Text, b.Importance, b.OnTapped = text, importance, tapped
	b.ExtendBaseWidget(b)
	return b
}

func (b *overlayButton) TypedKey(ev *fyne.KeyEvent) {
	switch ev.Name {
	case fyne.KeyReturn, fyne.KeyEnter:
		b.Tapped(nil)
	case fyne.KeyEscape:
		if b.onEscape != nil {
			b.onEscape()
		}
	default:
		b.Button.TypedKey(ev)
	}
}

// showOverlay opens a dialog over the picker, at least width wide, with
// buttons in the order given (without the icons refyne's stock dialogs
// put on theirs), and gives focus the keyboard. Hiding the picker closes
// it; onClosed runs however it closes.
func (f *fileDialog) showOverlay(title string, content fyne.CanvasObject, width float32, focus fyne.Focusable, onClosed func(), buttons ...*overlayButton) *dialog.CustomDialog {
	d := dialog.NewCustomWithoutButtons(title, content, f.parent)
	objects := make([]fyne.CanvasObject, len(buttons))
	for i, b := range buttons {
		b.onEscape = d.Hide
		objects[i] = b
	}
	d.SetButtons(objects)
	d.SetOnClosed(func() {
		if f.overlay == d {
			f.overlay, f.overlayFocus = nil, nil
		}
		onClosed()
	})

	f.overlay, f.overlayFocus = d, focus
	d.Show()
	fit := func() { d.Resize(fyne.NewSize(max(width, d.MinSize().Width), d.MinSize().Height)) }
	fit()
	fit() // wrapped text knows its height only once it has its width
	f.focusCanvas().Focus(focus)
	return d
}

// overlayKey gives a key typed while the overlay has nothing focused (the
// user clicked its title or message) to the control the overlay started
// on, so Escape, Return and typing keep working. It reports whether it did.
func (f *fileDialog) overlayKey(ev *fyne.KeyEvent, deliver bool) bool {
	if !f.refocusOverlay() {
		return false
	}
	if deliver {
		f.overlayFocus.TypedKey(ev)
	}
	return true
}

// refocusOverlay gives the keyboard back to the open overlay's field when
// nothing has it (a click beside the overlay drops it). It reports whether
// it did.
func (f *fileDialog) refocusOverlay() bool {
	c := f.focusCanvas()
	if f.overlay == nil || f.overlayFocus == nil || c == nil || c.Focused() != nil {
		return false
	}
	c.Focus(f.overlayFocus)
	return true
}

// newFolderName is the folder name typed as text. Leading spaces are
// dropped, as file managers do. Trailing ones are too, except on Windows,
// where a name cannot end with a space: there it is reported, like a
// trailing dot, rather than silently creating another name than typed.
func newFolderName(text, goos string) string {
	name := strings.TrimLeft(text, " \t")
	if goos != "windows" {
		name = strings.TrimRight(name, " \t")
	}
	return name
}

// checkNewFolderName says what is wrong with a new folder's name, if
// anything; ok reports whether Create can go ahead. An empty name only
// disables Create.
func (f *fileDialog) checkNewFolderName(text string) (problem string, ok bool) {
	name := newFolderName(text, runtime.GOOS)
	if strings.TrimSpace(name) == "" {
		return "", false
	}
	if i := strings.IndexFunc(name, func(r rune) bool { return isNameSeparator(r, runtime.GOOS) }); i >= 0 {
		return fmt.Sprintf(lang.L("“%s” can’t be used in a name"), name[i:i+1]), false
	}
	if err := validateName(name, runtime.GOOS); err != nil {
		return err.Error(), false
	}
	if e := f.listedEntry(name); e != nil {
		if e.isDir {
			return fmt.Sprintf(lang.L("A folder named “%s” already exists"), e.name), false
		}
		return fmt.Sprintf(lang.L("A file named “%s” already exists"), e.name), false
	}
	return "", true
}

// createFolder creates name in the current folder and returns it as the
// listing names it. It never creates missing parents.
func (f *fileDialog) createFolder(name string) (fyne.URI, error) {
	if f.dir.Scheme() == "file" {
		// Built like listed children (see readFileDir) so the key matches;
		// FromSlash keeps Windows UNC paths (//server/share) intact.
		p := listedChildPath(osPath(f.dir), name)
		return storage.NewFileURI(p), os.Mkdir(filepath.FromSlash(p), 0o750)
	}
	u, err := fsChild(f.dir, name)
	if err != nil {
		return nil, err
	}
	return u, fsCreateListable(u)
}

// enterNewFolder shows a folder the user just created.
func (f *fileDialog) enterNewFolder(u fyne.URI) {
	if f.isSaveMode() || f.isFolderMode() {
		f.navigateTo(u, loadRequest{})
		f.focusSaveName()
		return
	}
	f.reloadRevealing(u.String())
}

// uniqueName returns base, or "base 2", "base 3"... the first that is not
// taken.
func uniqueName(base string, taken func(string) bool) string {
	name := base
	for i := 2; taken(name); i++ {
		name = base + " " + strconv.Itoa(i)
	}
	return name
}
