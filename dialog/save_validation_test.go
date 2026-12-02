package dialog

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	fyne "github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/widget"
)

func TestValidateName(t *testing.T) {
	for _, tc := range []struct {
		name, goos, want string
	}{
		{"report.txt", "linux", ""},
		{"a:b?.txt", "linux", ""},
		{`back\slash`, "linux", ""},
		{".", "linux", "“.” can’t be used as a name"},
		{"..", "darwin", "“..” can’t be used as a name"},
		{"nul\x00byte", "linux", "“U+0000” can’t be used in a name"},
		{strings.Repeat("x", 256), "linux", "Name is too long"},
		{strings.Repeat("日", 100) + ".txt", "linux", "Name is too long"}, // 304 bytes
		{strings.Repeat("日", 100) + ".txt", "windows", ""},               // 104 UTF-16 units
		{strings.Repeat("x", 256), "windows", "Name is too long"},
		{strings.Repeat("é", 127) + "x", "linux", ""},
		{"a:b.txt", "windows", "“:” can’t be used in a name"},
		{"what?", "windows", "“?” can’t be used in a name"},
		{"tab\there", "windows", "“U+0009” can’t be used in a name"},
		{"CON", "windows", "“CON” is reserved by Windows"},
		{"lpt1.txt", "windows", "“lpt1” is reserved by Windows"},
		{"console.txt", "windows", ""},
		{"trailing.", "windows", "Names can’t end with a dot or a space"},
		{"trailing ", "windows", "Names can’t end with a dot or a space"},
		{"CON", "linux", ""},
	} {
		err := validateName(tc.name, tc.goos)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("validateName(%q, %s) = %q, want %q", tc.name, tc.goos, got, tc.want)
		}
	}
}

func TestSelectStem(t *testing.T) {
	test.NewTempApp(t)
	for _, tc := range []struct{ text, want string }{
		{"untitled.txt", "untitled"},
		{"archive.tar.gz", "archive"},
		{"a.b.c", "a.b"},
		{".bashrc", ".bashrc"},
		{"README", "README"},
		{"exports/report.txt", "report"},
		{"exports/", "exports/"},
		{"Ünïcødé.png", "Ünïcødé"},
	} {
		e := widget.NewEntry()
		w := test.NewWindow(e)
		w.Canvas().Focus(e)
		e.SetText(tc.text)
		selectStem(e)
		if got := e.SelectedText(); got != tc.want {
			t.Errorf("selectStem(%q) selected %q, want %q", tc.text, got, tc.want)
		}
		w.Close()
	}
}

// saveDialog shows a save dialog in a fresh folder of names, suggesting name.
func saveDialog(t *testing.T, name string, names ...string) (d *fileDialog, root string, saved *[]string) {
	t.Helper()
	w := newTestWindow(t)
	root = makeTree(t, names...)
	var got []string
	d = NewFileSave(func(wc fyne.URIWriteCloser, err error) {
		if err != nil {
			t.Errorf("the save callback never gets an error, got %v", err)
		}
		if wc != nil {
			got = append(got, nativePath(wc.URI()))
			_ = wc.Close()
		}
	}, w).(*fileDialog)
	d.SetFileName(name)
	showDialogAt(t, d, root)
	return d, root, &got
}

func TestSave_OpensWithTheStemSelected(t *testing.T) {
	d, _, _ := saveDialog(t, "untitled.txt", "a.txt")
	if d.focusCanvas().Focused() != d.saveName || d.saveName.SelectedText() != "untitled" {
		t.Fatalf("the name field should have the keyboard with the stem selected, got %q", d.saveName.SelectedText())
	}
	if d.open.Text != "Save" || d.open.Disabled() {
		t.Fatalf("confirm = %q disabled=%v", d.open.Text, d.open.Disabled())
	}
}

func TestSave_ReturnInTheNameSaves(t *testing.T) {
	d, root, saved := saveDialog(t, "new.txt")
	d.saveName.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if len(*saved) != 1 || (*saved)[0] != filepath.Join(root, "new.txt") || d.shown {
		t.Fatalf("Return should save and close, saved %v", *saved)
	}
}

func TestSave_LiveValidation(t *testing.T) {
	d, _, saved := saveDialog(t, "report.txt", "notes.txt", "drafts/")
	type want struct {
		hint    string
		imp     widget.Importance
		confirm string
		enabled bool
	}
	for _, tc := range []struct {
		text string
		want want
	}{
		{"report.txt", want{"", widget.MediumImportance, "Save", true}},
		{"", want{"", widget.MediumImportance, "Save", false}},
		{"  ", want{"", widget.MediumImportance, "Save", false}},
		{"missing/report.txt", want{"Folder “missing” doesn’t exist", widget.DangerImportance, "Save", false}},
		{"drafts/report.txt", want{"", widget.MediumImportance, "Save", true}},
		{"..", want{"“..” can’t be used as a name", widget.DangerImportance, "Save", false}},
		{strings.Repeat("n", 300), want{"Name is too long", widget.DangerImportance, "Save", false}},
		{"notes.txt", want{"Replaces existing file", widget.WarningImportance, "Save", true}},
		{"drafts", want{"“drafts” is a folder", widget.WarningImportance, "Open", true}},
		{"drafts/", want{"", widget.MediumImportance, "Open", true}},
	} {
		d.saveName.SetText(tc.text)
		got := want{d.saveHint.Text, d.saveHint.Importance, d.open.Text, !d.open.Disabled()}
		if tc.want.hint == "" {
			got.imp = widget.MediumImportance // no note shown, colour irrelevant
		}
		if got != tc.want {
			t.Errorf("%q: got %+v, want %+v", tc.text, got, tc.want)
		}
	}

	d.saveName.SetText("missing/report.txt")
	d.handleSaveTapped()
	if len(*saved) != 0 || !d.shown {
		t.Fatal("an invalid name never saves")
	}
}

func TestSave_TypedFolderOpensAndKeepsTheFileName(t *testing.T) {
	d, root, saved := saveDialog(t, "report.txt", "drafts/")
	d.saveName.SetText("dra")
	d.saveName.SetText("drafts")
	d.saveName.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if nativePath(d.dir) != filepath.Join(root, "drafts") || len(*saved) != 0 {
		t.Fatalf("a folder name opens the folder, at %s saved %v", d.dir.Path(), *saved)
	}
	if d.saveName.Text != "report.txt" || d.saveName.SelectedText() != "report" {
		t.Fatalf("the file name comes back, got %q (selected %q)", d.saveName.Text, d.saveName.SelectedText())
	}
}

func TestSave_SelectedFolderOpensWithoutRenaming(t *testing.T) {
	d, root, saved := saveDialog(t, "report.txt", "drafts/", "old.txt")
	selectNamed(t, d, "drafts")
	if d.saveName.Text != "report.txt" {
		t.Fatalf("selecting a folder keeps the typed name, got %q", d.saveName.Text)
	}
	if d.open.Text != "Open" {
		t.Fatalf("with a folder picked, the button opens it, got %q", d.open.Text)
	}
	// Clicking the button takes the keyboard from wherever it was first.
	d.focusCanvas().Focus(nil)
	d.confirm()
	if nativePath(d.dir) != filepath.Join(root, "drafts") || len(*saved) != 0 {
		t.Fatalf("Open should enter the folder, at %s", d.dir.Path())
	}

	// Back in the name field, the button saves again.
	d.Hide()
	d2, _, saved2 := saveDialog(t, "report.txt", "drafts/")
	selectNamed(t, d2, "drafts")
	d2.focusFileList(indexOfName(d2, "drafts")) // as a click does
	d2.focusCanvas().Focus(d2.saveName)
	if d2.open.Text != "Save" {
		t.Fatalf("editing the name makes the button save, got %q", d2.open.Text)
	}
	d2.confirm()
	if len(*saved2) != 1 {
		t.Fatal("Save should save in the current folder")
	}

	// A selected file lends its name.
	d3, _, _ := saveDialog(t, "report.txt", "old.txt")
	selectNamed(t, d3, "old.txt")
	if d3.saveName.Text != "old.txt" || d3.open.Text != "Save" {
		t.Fatalf("a file's name is taken, got %q / %q", d3.saveName.Text, d3.open.Text)
	}
	// Tab back to the field: its stem is selected, not whatever range the
	// previous name had selected.
	d3.focusFileList(indexOfName(d3, "old.txt"))
	d3.focusCanvas().Focus(d3.saveName)
	if got := d3.saveName.SelectedText(); got != "old" {
		t.Fatalf("the lent name's stem should be selected, got %q", got)
	}
}

func TestSave_FailureKeepsTheDialogAndExplains(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	if runtime.GOOS == "windows" {
		t.Skip("file modes cannot deny access on Windows")
	}
	d, root, saved := saveDialog(t, "new.txt", "locked/")
	locked := filepath.Join(root, "locked")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	d.saveName.SetText("locked/new.txt")
	d.confirm()
	if len(*saved) != 0 || !d.shown {
		t.Fatal("a failed save keeps the dialog and calls nothing")
	}
	if d.saveHint.Text != "Permission denied" || d.saveHint.Importance != widget.DangerImportance {
		t.Fatalf("the reason shows beside the name, got %q", d.saveHint.Text)
	}
	if !d.bannerBox.Visible() || d.banner.message.Text != "Can’t save “new.txt”: Permission denied" {
		t.Fatalf("banner = %q", d.banner.message.Text)
	}
	d.saveName.SetText("locked/other.txt")
	if d.saveHint.Text != "" {
		t.Fatal("editing the name clears the error")
	}
}

func TestSave_ReplaceCancelReturnsToTheName(t *testing.T) {
	d, _, saved := saveDialog(t, "notes.txt", "notes.txt")
	asked := 0
	d.confirmOverwrite = func(_ fyne.URI, confirm func(bool)) {
		asked++
		d.focusCanvas().Focus(nil) // the confirm dialog took the keyboard
		confirm(false)
	}
	d.confirm()
	if asked != 1 || len(*saved) != 0 {
		t.Fatalf("Save over a file asks first (asked %d)", asked)
	}
	if d.focusCanvas().Focused() != d.saveName || d.saveName.SelectedText() != "notes" {
		t.Fatal("after declining, the name is ready to change")
	}
}

// The real Replace File? dialog works from the keyboard: it starts on
// Cancel (Return keeps the file), Escape cancels too, and Replace saves.
func TestSave_ReplaceDialogKeyboard(t *testing.T) {
	d, _, saved := saveDialog(t, "notes.txt", "notes.txt")
	c := d.parent.Canvas()
	for _, key := range []fyne.KeyName{fyne.KeyReturn, fyne.KeyEscape} {
		d.confirm()
		cancel, ok := c.Focused().(*overlayButton)
		if !ok || cancel.Text != "Cancel" {
			t.Fatalf("Replace File? should start on Cancel, focused %T", c.Focused())
		}
		cancel.TypedKey(&fyne.KeyEvent{Name: key})
		if d.overlay != nil || len(*saved) != 0 {
			t.Fatalf("%s should close the question and keep the file", key)
		}
		if c.Focused() != d.saveName || d.saveName.SelectedText() != "notes" {
			t.Fatalf("after %s, the name is ready to change", key)
		}
	}

	d.confirm()
	var replace *overlayButton
	findObject(c.Overlays().Top(), func(o fyne.CanvasObject) bool {
		if b, ok := o.(*overlayButton); ok && b.Text == "Replace" {
			replace = b
			return true
		}
		return false
	})
	if replace == nil {
		t.Fatal("Replace button not found")
	}
	replace.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if len(*saved) != 1 || d.shown {
		t.Fatalf("Replace should save and close, saved %v", *saved)
	}
}

// Entering a folder typed after a path ("tree/readonly.mp4", then "tree")
// brought the whole path back, now wrong inside tree.
func TestSave_TypedFolderAfterAPathKeepsOnlyTheName(t *testing.T) {
	d, root, saved := saveDialog(t, "report.txt", "tree/readonly.mp4")
	d.saveName.SetText("tree/readonly.mp4")
	d.saveName.SetText("tree")
	d.saveName.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if nativePath(d.dir) != filepath.Join(root, "tree") || len(*saved) != 0 {
		t.Fatalf("the folder opens, at %s saved %v", d.dir.Path(), *saved)
	}
	if d.saveName.Text != "readonly.mp4" || d.open.Disabled() {
		t.Fatalf("only the name comes back, got %q (Save disabled %v)", d.saveName.Text, d.open.Disabled())
	}
	if sel := d.selectionInOrder(); len(sel) != 1 || sel[0].Name() != "readonly.mp4" {
		t.Fatalf("the file it would replace is selected, got %v", sel)
	}
}

// The file a typed name would replace is selected while typing, and
// deselected when the name moves on; a file the user picked stays picked.
func TestSave_TypingFollowsTheFileItWouldReplace(t *testing.T) {
	d, _, _ := saveDialog(t, "new.txt", "a.txt", "notes.txt")
	selected := func() []string {
		var names []string
		for _, u := range d.selectionInOrder() {
			names = append(names, u.Name())
		}
		return names
	}
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"notes", nil},
		{"notes.txt", []string{"notes.txt"}},
		{"notes.txt2", nil},
		{"a.txt", []string{"a.txt"}},
		{"", nil},
	} {
		d.saveName.SetText(tc.text)
		if got := selected(); !slices.Equal(got, tc.want) {
			t.Errorf("%q: selected %v, want %v", tc.text, got, tc.want)
		}
	}

	selectNamed(t, d, "a.txt")
	d.saveName.SetText("other.txt")
	if got := selected(); !slices.Equal(got, []string{"a.txt"}) {
		t.Fatalf("a selection the user made stays, got %v", got)
	}

	// Revealed by typing, then clicked: now the user's choice.
	d.saveName.SetText("notes.txt")
	selectNamed(t, d, "notes.txt")
	d.saveName.SetText("notes.tx")
	if got := selected(); !slices.Equal(got, []string{"notes.txt"}) {
		t.Fatalf("a revealed file the user then clicked stays, got %v", got)
	}
}

// A name whose file the search hides lets go of the file revealed for the
// previous name, and an edit made while F5 is listing is revealed after it.
func TestSave_RevealFollowsSearchAndReloads(t *testing.T) {
	d, _, _ := saveDialog(t, "new.txt", "alpha.txt", "beta.txt")
	d.searchEntry.SetText("alpha")
	d.saveName.SetText("alpha.txt")
	d.saveName.SetText("beta.txt")
	if sel := d.selectionInOrder(); len(sel) != 0 {
		t.Fatalf("alpha.txt should be let go, selected %v", sel)
	}
	d.searchEntry.SetText("")

	selectNamed(t, d, "alpha.txt")
	var pending []func()
	origStart := startAsync
	startAsync = func(fn func()) { pending = append(pending, fn) }
	t.Cleanup(func() { startAsync = origStart })
	d.reload()
	d.saveName.SetText("beta.txt")
	for _, fn := range pending {
		fn()
	}
	if sel := d.selectionInOrder(); len(sel) != 1 || sel[0].Name() != "beta.txt" {
		t.Fatalf("the name typed during the reload should be revealed, got %v", sel)
	}
}
