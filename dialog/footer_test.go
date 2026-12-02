package dialog

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/widget"
)

// selectNamed selects the listed items called names, as a Ctrl-click would.
func selectNamed(t *testing.T, d *fileDialog, names ...string) {
	t.Helper()
	var ids []int
	for _, n := range names {
		id := indexOfName(d, n)
		if id < 0 {
			t.Fatalf("%s is not listed", n)
		}
		ids = append(ids, id)
	}
	if len(ids) == 1 {
		d.Select(ids[0])
		return
	}
	d.SelectMultiple(ids)
}

func TestFooter_OpenSummaryAndConfirm(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "docs/", "more/", "a.txt", "b.png", ".hidden")
	d.allowMultiple = true
	d.showHidden = false
	d.reload()

	// What the footer shows, not what it would compute: it must be kept up
	// to date by every change.
	check := func(what, primary, secondary, confirm string, enabled bool) {
		t.Helper()
		gotPrimary, gotSecondary := d.fileName.Text, d.status.secondary.Text
		if gotPrimary != primary || gotSecondary != secondary || d.open.Text != confirm || d.open.Disabled() == enabled {
			t.Fatalf("%s: got %q / %q, %q enabled=%v; want %q / %q, %q enabled=%v",
				what, gotPrimary, gotSecondary, d.open.Text, !d.open.Disabled(), primary, secondary, confirm, enabled)
		}
	}

	check("nothing selected", "", "4 items · 1 hidden", "Open", false)

	selectNamed(t, d, "a.txt")
	check("one file", "a.txt", "1 byte · Plain Text", "Open", true)
	if d.status.icon.Hidden {
		t.Fatal("a single selection shows its icon")
	}

	selectNamed(t, d, "docs")
	check("one folder", "docs", "Folder", "Open", true)

	selectNamed(t, d, "a.txt", "b.png")
	check("two files", "2 items selected", "2 bytes", "Open 2 Files", true)

	selectNamed(t, d, "docs", "a.txt", "b.png")
	check("mixed", "3 items selected", "2 bytes · 1 folder ignored", "Open 2 Files", true)

	selectNamed(t, d, "docs", "more")
	check("folders only", "2 items selected", "Select files to open", "Open", false)

	d.clearSelection()
	d.searchEntry.SetText("png")
	check("searching", "", "1 of 4 items", "Open", false)
	d.searchEntry.SetText("")
	check("search cleared", "", "4 items · 1 hidden", "Open", false)
}

func TestFooter_EmptyFolderHasNoCount(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, ".hidden")
	if s := d.footerState(); s.secondary != "" {
		t.Fatalf("the content state explains an empty listing, footer says %q", s.secondary)
	}
}

func TestFooter_ConfirmWidthKeepsCancelInPlace(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt", "b.txt")
	d.allowMultiple = true
	d.open.minWidth = d.confirmWidth()
	cancelX := func() float32 { return d.dismiss.Position().X }
	d.footerRow.Refresh()

	before := cancelX()
	selectNamed(t, d, "a.txt", "b.txt")
	d.footerRow.Refresh()
	if d.open.Text != "Open 2 Files" || cancelX() != before {
		t.Fatalf("Cancel moved from %v to %v when the label became %q", before, cancelX(), d.open.Text)
	}
}

func TestOpen_MixedSelectionReturnsFilesInDisplayOrder(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "docs/", "c.txt", "a.txt", "b.txt")
	d.allowMultiple = true
	var got []string
	d.callback = func(r []fyne.URIReadCloser, err error) {
		for _, rc := range r {
			got = append(got, rc.URI().Name())
			_ = rc.Close()
		}
	}
	d.setSortOrder(sortByName, false) // c, b, a
	d.SelectAll()
	d.confirm()
	if strings.Join(got, ",") != "c.txt,b.txt,a.txt" {
		t.Fatalf("Open should return the files in display order without folders, got %v", got)
	}
}

func TestOpen_UnreadableFileKeepsTheDialogOpen(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	if runtime.GOOS == "windows" {
		t.Skip("file modes cannot deny reading on Windows")
	}
	d, root := openTreeDialog(t, openDialogModeFile, "a.txt", "secret.txt")
	d.allowMultiple = true
	secret := filepath.Join(root, "secret.txt")
	if err := os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(secret, 0o644) })

	called := false
	d.callback = func(rs []fyne.URIReadCloser, err error) { closeReaders(rs, err); called = true }
	d.SelectAll()
	d.confirm()

	if called || !d.shown {
		t.Fatalf("a failed open must keep the dialog and call nothing (called=%v shown=%v)", called, d.shown)
	}
	if msg := d.banner.message.Text; !d.bannerBox.Visible() || msg != "Can’t open “secret.txt”: Permission denied" {
		t.Fatalf("the banner should explain the failure, got %q", msg)
	}
}

func TestFolderFooter_NamesWhatSelectFolderReturns(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFolder, "Projects/", "notes.txt")
	s := d.footerState()
	if d.open.Text != "Choose Folder" || s.primary != filepath.Base(root) || s.secondary != "Current folder" {
		t.Fatalf("folder mode: %q, %q / %q", d.open.Text, s.primary, s.secondary)
	}
	if got := d.header.title.Text; got != "Choose Folder" {
		t.Fatalf("title = %q", got)
	}
	selectNamed(t, d, "Projects")
	if s := d.footerState(); s.primary != "Projects" || s.secondary != "Selected folder" {
		t.Fatalf("selected: %q / %q", s.primary, s.secondary)
	}
}

func TestFilterChip(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.png", "b.jpg", "notes.txt")
	if d.filterChip.Visible() {
		t.Fatal("no filter, no chip")
	}
	d.SetFilter(storage.NewExtensionFileFilter([]string{".png", ".jpg"}))
	if !d.filterChip.Visible() || d.filterChip.Text != "Images (.png, .jpg)" {
		t.Fatalf("chip = %q visible=%v", d.filterChip.Text, d.filterChip.Visible())
	}
	if got := strings.Join(filteredNames(d), ","); got != "a.png,b.jpg" {
		t.Fatalf("filtered listing = %s", got)
	}

	test.Tap(d.filterChip)
	if d.activeMenu == nil {
		t.Fatal("the chip opens its menu")
	}
	runMenuItem(t, d.filterMenu(), "All Files")
	if d.filterChip.Text != "All Files" || !strings.Contains(strings.Join(filteredNames(d), ","), "notes.txt") {
		t.Fatalf("All Files should list everything, chip %q, listing %v", d.filterChip.Text, filteredNames(d))
	}
	if item := findMenuItem(d.filterMenu(), "All Files"); item == nil || !item.Checked {
		t.Fatal("All Files is checked once chosen")
	}

	// A new filter from the host applies again.
	d.SetFilter(storage.NewExtensionFileFilter([]string{".txt"}))
	if d.filterChip.Text != ".txt" || strings.Join(filteredNames(d), ",") != "notes.txt" {
		t.Fatalf("SetFilter should reapply, chip %q, listing %v", d.filterChip.Text, filteredNames(d))
	}

	f, _ := openTreeDialog(t, openDialogModeFolder, "x/")
	f.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
	if f.filterChip.Visible() {
		t.Fatal("a folder dialog never shows the chip")
	}
}

func TestFilterChip_FilteredOutStateOffersAllFiles(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "notes.txt")
	d.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
	spec := d.contentStateSpec()
	if spec.kind != stateFilteredOut || spec.onAction == nil {
		t.Fatalf("expected the filtered-out state with an action, got %+v", spec)
	}
	spec.onAction()
	if d.filterChip.Text != "All Files" || len(d.fileList.filtered) != 1 {
		t.Fatal("Show All Files should lift the filter")
	}
}

func TestDescribeFilter(t *testing.T) {
	for _, tc := range []struct {
		filter storage.FileFilter
		short  string
		full   string
	}{
		{storage.NewExtensionFileFilter([]string{".srt"}), ".srt", ".srt"},
		{storage.NewExtensionFileFilter([]string{".png", ".jpg", ".gif", ".webp", ".bmp"}),
			"Images (.png, .jpg, .gif +2)", "Images (.png, .jpg, .gif, .webp, .bmp)"},
		{storage.NewExtensionFileFilter([]string{".png", ".txt"}), ".png, .txt", ".png, .txt"},
		{storage.NewMimeTypeFileFilter([]string{"image/png", "image/*"}), "Images (image/png, image/*)", "Images (image/png, image/*)"},
		{storage.NewExtensionFileFilter(nil), "Filtered", "Filtered"},
	} {
		if got := filterLabel(tc.filter); got != tc.short {
			t.Errorf("filterLabel = %q, want %q", got, tc.short)
		}
		if got := filterDescription(tc.filter); got != tc.full {
			t.Errorf("filterDescription = %q, want %q", got, tc.full)
		}
	}
}

func TestLifecycle_OnClosedFiresOncePerShowing(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	closed, results := 0, 0
	d.callback = func(rs []fyne.URIReadCloser, err error) { closeReaders(rs, err); results++ }
	d.SetOnClosed(func() {
		closed++
		if results != closed {
			t.Error("the result callback runs before OnClosed")
		}
	})

	d.cancel()
	d.Hide()
	d.Dismiss()
	if closed != 1 || results != 1 {
		t.Fatalf("cancel then Hide twice: closed %d, results %d", closed, results)
	}

	d.Show()
	d.Show() // ignored while shown
	d.handleEscape()
	if closed != 2 || results != 2 {
		t.Fatalf("Escape should close once more, got %d", closed)
	}

	d.Show()
	selectNamed(t, d, "a.txt")
	d.confirm()
	if closed != 3 || results != 3 {
		t.Fatalf("confirm: closed %d, results %d", closed, results)
	}
}

func TestLifecycle_HideClosesWhatTheDialogOpened(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	w := d.parent
	base := len(w.Canvas().Overlays().List())
	d.showNewFolderDialog()
	if len(w.Canvas().Overlays().List()) != base+1 {
		t.Fatal("New Folder should open above the dialog")
	}
	d.Hide()
	if n := len(w.Canvas().Overlays().List()); n != base-1 {
		t.Fatalf("Hide should close New Folder and the dialog, %d overlays left (from %d)", n, base)
	}
	d.Hide() // idempotent
}

func TestSetters_ConfirmDismissAndTitle(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	d.SetConfirmText("Import")
	d.SetDismissText("Close")
	d.SetTitleText("Import Photos")
	selectNamed(t, d, "a.txt")
	if d.open.Text != "Import" || d.dismiss.Text != "Close" || d.header.title.Text != "Import Photos" {
		t.Fatalf("got %q / %q / %q", d.open.Text, d.dismiss.Text, d.header.title.Text)
	}
	var _ FileDialog = d
}

func TestLastFolder_RememberedPerMode(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "Projects/", "Projects/x.txt", "home/")
	projects := filepath.Join(root, "Projects")
	newDialog := func(mode openDialogMode) *fileDialog {
		d := newDialogBase(w)
		d.mode = mode
		d.callback = func(r []fyne.URIReadCloser, _ error) {
			for _, rc := range r {
				_ = rc.Close()
			}
		}
		d.folderCallback = func(fyne.ListableURI, error) {}
		d.dir = listerFor(t, filepath.Join(root, "home"))
		t.Cleanup(d.Hide)
		return d
	}

	first := newDialog(openDialogModeFile)
	first.Show()
	first.SetLocation(listerFor(t, projects))
	selectNamed(t, first, "x.txt")
	first.confirm()

	again := newDialog(openDialogModeFile)
	again.Show()
	if nativePath(again.dir) != projects {
		t.Fatalf("an open dialog should start where the last one was confirmed, got %s", again.dir.Path())
	}
	folder := newDialog(openDialogModeFolder)
	folder.Show()
	if filepath.Base(folder.dir.Path()) != "home" {
		t.Fatalf("each mode remembers its own folder, got %s", folder.dir.Path())
	}

	explicit := newDialog(openDialogModeFile)
	explicit.SetLocation(listerFor(t, root))
	explicit.Show()
	if nativePath(explicit.dir) != root {
		t.Fatalf("SetLocation wins over the remembered folder, got %s", explicit.dir.Path())
	}

	optOut := newDialog(openDialogModeFile)
	optOut.SetRememberLocation(false)
	optOut.Show()
	if filepath.Base(optOut.dir.Path()) != "home" {
		t.Fatalf("SetRememberLocation(false) opts out, got %s", optOut.dir.Path())
	}

	// A remembered folder that has gone falls back quietly.
	if err := os.RemoveAll(projects); err != nil {
		t.Fatal(err)
	}
	gone := newDialog(openDialogModeFile)
	gone.Show()
	if filepath.Base(gone.dir.Path()) != "home" || gone.lastLoadErr != nil || gone.bannerBox.Visible() {
		t.Fatalf("a vanished folder should fall back without an error, at %s err %v", gone.dir.Path(), gone.lastLoadErr)
	}
}

// findObject walks the widget tree under root depth-first and returns the
// first object that matches.
func findObject(root fyne.CanvasObject, match func(fyne.CanvasObject) bool) fyne.CanvasObject {
	if root == nil {
		return nil
	}
	if match(root) {
		return root
	}
	var children []fyne.CanvasObject
	switch o := root.(type) {
	case *fyne.Container:
		children = o.Objects
	case fyne.Widget:
		children = test.WidgetRenderer(o).Objects()
	}
	for _, c := range children {
		if found := findObject(c, match); found != nil {
			return found
		}
	}
	return nil
}

// overlayParts finds the New Folder dialog's name field, note and Create
// button in the top overlay.
func overlayParts(t *testing.T, d *fileDialog) (entry *dialogEntry, note *widget.Label, create *widget.Button) {
	t.Helper()
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch w := o.(type) {
		case *dialogEntry:
			entry = w
		case *widget.Label:
			if w.Importance == widget.DangerImportance {
				note = w
			}
		case *overlayButton:
			if w.Text == "Create" {
				create = &w.Button
			}
		}
		switch c := o.(type) {
		case *fyne.Container:
			for _, child := range c.Objects {
				walk(child)
			}
		case fyne.Widget:
			for _, child := range test.WidgetRenderer(c).Objects() {
				walk(child)
			}
		}
	}
	walk(d.parent.Canvas().Overlays().Top())
	if entry == nil || note == nil || create == nil {
		t.Fatal("New Folder dialog parts not found")
	}
	return entry, note, create
}

func TestNewFolder_ValidatesLiveAndSelectsTheFolder(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "New Folder/", "notes.txt")
	d.showNewFolderDialog()
	entry, note, create := overlayParts(t, d)
	if entry.Text != "New Folder 2" || entry.SelectedText() != "New Folder 2" || create.Disabled() {
		t.Fatalf("prefill %q (selected %q), create disabled=%v", entry.Text, entry.SelectedText(), create.Disabled())
	}

	for _, tc := range []struct{ text, note string }{
		{"New Folder", "A folder named “New Folder” already exists"},
		{"notes.txt", "A file named “notes.txt” already exists"},
		{"a/b", "“/” can’t be used in a name"},
		{"..", "“..” can’t be used as a name"},
		{"   ", ""},
	} {
		entry.SetText(tc.text)
		if note.Text != tc.note || !create.Disabled() {
			t.Fatalf("%q: note %q, create disabled=%v", tc.text, note.Text, create.Disabled())
		}
	}

	entry.SetText("Reports")
	if note.Text != "" || create.Disabled() {
		t.Fatalf("a new name is fine, note %q", note.Text)
	}
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if info, err := os.Stat(filepath.Join(root, "Reports")); err != nil || !info.IsDir() {
		t.Fatalf("Return should create the folder: %v", err)
	}
	if sel := d.selectionInOrder(); len(sel) != 1 || sel[0].Name() != "Reports" || d.overlay != nil {
		t.Fatalf("an open dialog selects the new folder, got %v", sel)
	}
}

func TestNewFolder_SaveDialogEntersIt(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeSave, "a.txt")
	d.SetFileName("report.txt")
	d.showNewFolderDialog()
	entry, _, _ := overlayParts(t, d)
	if entry.Text != "New Folder" {
		t.Fatalf("prefill %q", entry.Text)
	}
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if nativePath(d.dir) != filepath.Join(root, "New Folder") {
		t.Fatalf("save mode enters the new folder, at %s", d.dir.Path())
	}
	if d.saveName.Text != "report.txt" || d.focusCanvas().Focused() != d.saveName || d.saveName.SelectedText() != "report" {
		t.Fatalf("the name field is ready to save: %q focused=%v selected %q",
			d.saveName.Text, d.focusCanvas().Focused() == d.saveName, d.saveName.SelectedText())
	}
}

func TestNewFolder_EscapeCancels(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a.txt")
	d.showNewFolderDialog()
	entry, _, _ := overlayParts(t, d)
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if d.overlay != nil || !d.shown {
		t.Fatal("Escape closes only the New Folder dialog")
	}
	if _, err := os.Stat(filepath.Join(root, "New Folder")); err == nil {
		t.Fatal("nothing is created on cancel")
	}
	if d.focusCanvas().Focused() == nil {
		t.Fatal("the keyboard returns to the dialog")
	}
}

func TestUniqueName(t *testing.T) {
	taken := map[string]bool{"New Folder": true, "New Folder 2": true}
	if got := uniqueName("New Folder", func(n string) bool { return taken[n] }); got != "New Folder 3" {
		t.Fatalf("got %q", got)
	}
	if got := uniqueName("Fresh", func(string) bool { return false }); got != "Fresh" {
		t.Fatalf("got %q", got)
	}
}

// A footer button reached with Tab presses with Return as well as Space
// (refyne's Button only knows Space).
func TestFooter_ReturnPressesAFocusedButton(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	cancelled := false
	d.callback = func(r []fyne.URIReadCloser, _ error) { cancelled = r == nil }
	d.focusCanvas().Focus(d.dismiss)
	d.dismiss.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if d.shown || !cancelled {
		t.Fatal("Return on Cancel should cancel the dialog")
	}
}

// A click on New Folder's title or message clears the focus; Escape, typing
// and Return still reach the dialog's field.
func TestNewFolder_KeysWorkAfterFocusIsLost(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a.txt")
	c := d.parent.Canvas()

	d.showNewFolderDialog()
	c.Unfocus()
	c.OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if d.overlay != nil {
		t.Fatal("Escape should close New Folder")
	}

	d.showNewFolderDialog()
	entry := c.Focused().(*dialogEntry)
	entry.SetText("")
	c.Unfocus()
	c.OnTypedRune()('Z')
	if c.Focused() != fyne.Focusable(entry) {
		t.Fatal("typing should return to the name field")
	}
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // as the driver now delivers it
	if d.overlay != nil || indexOfName(d, "Z") < 0 {
		t.Fatalf("typing and Return should create Z, overlay open %v, listing in %s", d.overlay != nil, root)
	}
}

// The count says what the file type filter leaves out, as it does hidden
// files, so the folder does not look smaller than it is.
func TestFooter_CountsFilteredFiles(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "docs/", "a.png", "b.txt", "c.txt", ".hidden")
	d.showHidden = false
	d.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
	if got := d.status.secondary.Text; got != "2 items · 2 filtered · 1 hidden" {
		t.Fatalf("got %q", got)
	}
}

// A trailing space was trimmed silently on Windows, so the folder created
// was not the one typed, while a trailing dot was reported.
func TestNewFolderName(t *testing.T) {
	tt := []struct {
		in, goos, want string
		invalid        bool
	}{
		{"  Clips  ", "linux", "Clips", false},
		{"  Clips  ", "windows", "Clips  ", true},
		{"   ", "windows", "", false},
	}
	for _, tc := range tt {
		t.Run(tc.goos+" "+tc.in, func(t *testing.T) {
			got := newFolderName(tc.in, tc.goos)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if invalid := got != "" && validateName(got, tc.goos) != nil; invalid != tc.invalid {
				t.Fatalf("reported %v, want %v", invalid, tc.invalid)
			}
		})
	}
}

// In a narrow dialog (go2tv's window) the item count ran into the filter
// chip; it now drops trailing parts, then shortens.
func TestFitStatusDetails(t *testing.T) {
	measure := func(s string) float32 { return float32(len([]rune(s))) }
	const details = "33 items · 7 filtered · 2 hidden"
	tt := []struct {
		width float32
		want  string
	}{
		{100, details},
		{22, "33 items · 7 filtered"},
		{10, "33 items"},
		{6, "33 it…"},
		{0, ""},
	}
	for _, tc := range tt {
		got := fitStatusDetails(details, tc.width, measure)
		if got != tc.want {
			t.Errorf("width %v: got %q, want %q", tc.width, got, tc.want)
		}
		if measure(got) > tc.width {
			t.Errorf("width %v: %q does not fit", tc.width, got)
		}
	}
}
