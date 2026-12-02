package dialog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/widget"
)

// maxNameLength is the longest file name most file systems accept: 255
// bytes on Unix file systems, 255 UTF-16 code units on Windows (NTFS).
const maxNameLength = 255

func nameTooLong(name, goos string) bool {
	if goos == "windows" {
		return len(utf16.Encode([]rune(name))) > maxNameLength
	}
	return len(name) > maxNameLength
}

// windowsReserved are the device names Windows refuses as file names, with
// or without an extension ("con.txt" too).
var windowsReserved = func() map[string]bool {
	m := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}
	for i := 1; i <= 9; i++ {
		m[fmt.Sprintf("COM%d", i)] = true
		m[fmt.Sprintf("LPT%d", i)] = true
	}
	return m
}()

// validateName checks a single file or folder name (no separators) against
// the rules of goos's file systems. The messages name what is wrong.
func validateName(name, goos string) error {
	switch {
	case name == "." || name == "..":
		return fmt.Errorf(lang.L("“%s” can’t be used as a name"), name)
	case nameTooLong(name, goos):
		return errors.New(lang.L("Name is too long"))
	}
	for _, r := range name {
		if r == 0 || goos == "windows" && (r < 32 || strings.ContainsRune(`<>:"|?*`, r)) {
			return fmt.Errorf(lang.L("“%s” can’t be used in a name"), printableRune(r))
		}
	}
	if goos == "windows" {
		if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			return errors.New(lang.L("Names can’t end with a dot or a space"))
		}
		device, _, _ := strings.Cut(name, ".")
		if windowsReserved[strings.ToUpper(strings.TrimSpace(device))] {
			return fmt.Errorf(lang.L("“%s” is reserved by Windows"), device)
		}
	}
	return nil
}

// printableRune shows r in a message, naming the invisible ones.
func printableRune(r rune) string {
	if r < 32 {
		return fmt.Sprintf("U+%04X", r)
	}
	return string(r)
}

// isNameSeparator reports whether r separates folders in a typed path on
// goos. A backslash is an ordinary name character outside Windows.
func isNameSeparator(r rune, goos string) bool {
	return r == '/' || r == '\\' && goos == "windows"
}

// splitTypedName splits a typed save name at its last separator: "a/b.txt"
// is ("a/", "b.txt"); a name ending in a separator has no base.
func splitTypedName(s, goos string) (dir, base string) {
	i := strings.LastIndexFunc(s, func(r rune) bool { return isNameSeparator(r, goos) })
	return s[:i+1], s[i+1:]
}

// stemLength is the number of runes of name that come before its extension
// (".txt"; ".tar.gz" counts as one). Dotfiles and names without an
// extension are all stem.
func stemLength(name string) int {
	return len([]rune(name)) - len([]rune(kindExtension(name, false)))
}

// selectStem selects the stem of the base name in e (“report” in
// “exports/report.txt”), so typing replaces the name and keeps the folder and
// the extension, as file managers do on rename. Names without an extension
// are selected whole. e must have the keyboard already: focusing an entry
// afterwards resets its selection.
func selectStem(e *widget.Entry) {
	text := []rune(e.Text)
	_, base := splitTypedName(e.Text, runtime.GOOS)
	start := len(text) - len([]rune(base))
	end := start + stemLength(base)
	e.TypedShortcut(&fyne.ShortcutSelectAll{})
	if base == "" || start == 0 && end == len(text) || end == start {
		return
	}
	// Entry has no API to select a range: collapse the selection to the
	// start, then extend it with Shift+Right as a user would.
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyLeft})
	e.CursorRow, e.CursorColumn = 0, start
	e.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	for range end - start {
		e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	}
	e.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
}

// saveCheck is what the save dialog knows about the typed name, updated on
// every keystroke.
type saveCheck struct {
	// empty: nothing typed yet; Save is disabled without a message.
	empty bool
	// err says why the name cannot be saved; Save is disabled.
	err error
	// folder: the name is an existing folder, which the confirm button
	// opens instead of saving over.
	folder bool
	// replaces: a file of that name exists; Save asks before replacing it.
	// A package (macOS) is neither: it can be neither replaced nor entered
	// by name, so it is an error.
	replaces bool
	base     string
}

// checkSaveName checks the typed save name. A plain name is answered from
// the listing; a path ("drafts/report.txt", "~/x.txt") needs its folder to
// exist, which is checked on disk for local paths.
func (f *fileDialog) checkSaveName(raw string) saveCheck {
	text := unquotePath(raw)
	if text == "" {
		return saveCheck{empty: true}
	}
	goos := runtime.GOOS
	dir, base := splitTypedName(text, goos)
	c := saveCheck{base: base}
	if base != "" {
		if c.err = validateName(base, goos); c.err != nil {
			return c
		}
	}
	if dir == "" {
		if e := f.listedEntry(base); e != nil {
			if e.isPackage {
				c.err = fmt.Errorf(lang.L("“%s” is a package"), e.name)
				return c
			}
			c.folder, c.replaces = e.isDir, !e.isDir
		}
		return c
	}

	// The checks below go to disk. A watch reload has no new name to check,
	// and must not wait on a typed path's share that stopped answering (any
	// folder on the path may be a mount or a link to one). Its answer may
	// be stale; Save checks again, and says why it cannot save.
	key := raw
	if f.dir != nil {
		key = f.dir.String() + "\x00" + raw
	}
	if f.watchCommit {
		if f.diskCheck.key == key && f.diskCheck.c.err == nil {
			return f.diskCheck.c
		}
		// Not checked, or refused before: the folder may be back. Leave
		// Save usable; it checks again.
		return c
	}
	c = f.checkSaveNameOnDisk(raw, base, c)
	f.diskCheck.key, f.diskCheck.c = key, c
	return c
}

// checkSaveNameOnDisk completes c for a typed path with a folder part,
// checking the folder (and the file) on disk for local paths.
func (f *fileDialog) checkSaveNameOnDisk(raw, base string, c saveCheck) saveCheck {
	target, err := f.saveTargetURI(raw) // as saving resolves it: unquoted once
	if err != nil {
		c.err = errors.New(lang.L("Invalid file name"))
		return c
	}
	if target.Scheme() != "file" || isUNC(target) {
		// Remote folders are checked when saving: this runs on every
		// keystroke, and a network path being typed ("\\na", "\\nas\s")
		// would wait on name lookups each time.
		return c
	}
	p := filepath.FromSlash(osPath(target))
	if base == "" {
		// "drafts/": a folder to open.
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			c.folder = true
		} else {
			c.err = fmt.Errorf(lang.L("Folder “%s” doesn’t exist"), filepath.Base(p))
		}
		return c
	}
	if info, err := os.Stat(filepath.Dir(p)); err != nil || !info.IsDir() {
		c.err = fmt.Errorf(lang.L("Folder “%s” doesn’t exist"), filepath.Base(filepath.Dir(p)))
		return c
	}
	if info, err := os.Stat(p); err == nil {
		if info.IsDir() && isPackageAt(p, true) {
			c.err = fmt.Errorf(lang.L("“%s” is a package"), filepath.Base(p))
			return c
		}
		c.folder, c.replaces = info.IsDir(), !info.IsDir()
	}
	return c
}

// listedEntry finds the listed item called name, ignoring case where the
// file system does (Windows and macOS).
func (f *fileDialog) listedEntry(name string) *fileEntry {
	if f.fileList == nil {
		return nil
	}
	foldCase := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	for _, u := range f.fileList.files {
		e := f.fileList.entry(u)
		if e.name == name || foldCase && strings.EqualFold(e.name, name) {
			return e
		}
	}
	return nil
}

// looksLikeFileName reports whether a typed save name is a file name worth
// coming back to (it has an extension), rather than a folder being typed.
func looksLikeFileName(s string) bool {
	_, base := splitTypedName(unquotePath(s), runtime.GOOS)
	return base != "" && stemLength(base) < len([]rune(base))
}
