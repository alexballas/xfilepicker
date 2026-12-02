package dialog

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A file another app adds or deletes shows up without F5, and the selection
// survives the reload.
func TestCheckFolder_ReloadsChangedFolder(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt", "b.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)
	d.Select(indexOfName(d, "a.txt"))

	touch := func() {
		// Some file systems keep whole seconds: move the time on visibly.
		later := time.Now().Add(time.Minute)
		if err := os.Chtimes(root, later, later); err != nil {
			t.Fatal(err)
		}
	}

	d.checkFolder()
	if got := filteredNames(d); len(got) != 2 {
		t.Fatalf("an unchanged folder must not change, got %v", got)
	}

	if err := os.WriteFile(filepath.Join(root, "c.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "b.txt")); err != nil {
		t.Fatal(err)
	}
	touch()
	d.checkFolder()

	got := filteredNames(d)
	if !slices.Contains(got, "c.txt") || slices.Contains(got, "b.txt") {
		t.Fatalf("the listing should follow the folder, got %v", got)
	}
	if id := indexOfName(d, "a.txt"); id < 0 || !d.IsSelected(d.fileList.filtered[id]) {
		t.Fatal("the selection should survive the reload")
	}
}

// A reload keeps what the user selected while the folder was being read,
// not what was selected when it started.
func TestReload_KeepsSelectionMadeDuringTheListing(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt", "b.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)
	d.Select(indexOfName(d, "a.txt"))

	var pending []func()
	origStart := startAsync
	startAsync = func(fn func()) { pending = append(pending, fn) }
	t.Cleanup(func() { startAsync = origStart })

	d.reloadWith(loadRequest{kind: loadReload, auto: true})
	d.Select(indexOfName(d, "b.txt"))
	if len(pending) != 1 {
		t.Fatalf("expected one background listing, got %d", len(pending))
	}
	pending[0]()

	if sel := d.selectionInOrder(); len(sel) != 1 || sel[0].Name() != "b.txt" {
		t.Fatalf("the reload put back the old selection, got %v", sel)
	}
}

// A message the user has not dismissed survives a watch reload.
func TestCheckFolder_KeepsTheBanner(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)
	d.showBanner("Can’t open “x”", nil)

	later := time.Now().Add(time.Minute)
	if err := os.WriteFile(filepath.Join(root, "b.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(root, later, later); err != nil {
		t.Fatal(err)
	}
	d.checkFolder()
	if !slices.Contains(filteredNames(d), "b.txt") || !d.bannerBox.Visible() {
		t.Fatalf("the folder should reload and keep the banner, listed %v banner %v", filteredNames(d), d.bannerBox.Visible())
	}
}

// A reload must not take away a folder the user picked in a save dialog
// because the typed name matches a file (Open would turn back into Save).
func TestReload_SaveKeepsThePickedFolder(t *testing.T) {
	d, root, _ := saveDialog(t, "report.txt", "report.txt", "drafts/")
	selectNamed(t, d, "drafts")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(root, later, later); err != nil {
		t.Fatal(err)
	}
	d.checkFolder()
	if sel := d.selectionInOrder(); len(sel) != 1 || sel[0].Name() != "drafts" || d.open.Text != "Open" {
		t.Fatalf("the picked folder should stay selected, got %v (button %q)", sel, d.open.Text)
	}
}

// Closing the window the picker is over ends the watch.
func TestCheckFolder_StopsWhenTheParentCloses(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)
	d.watchStop = make(chan struct{})
	w.Close()
	d.checkFolder()
	if d.watchStop != nil {
		t.Fatal("the watch should stop once the parent window is closed")
	}
}

// A watch reload does not check a typed path on disk again (a share on it
// may hang), so its answer can be stale; Save checks afresh and says why.
func TestSave_StaleTypedPathIsCheckedOnSave(t *testing.T) {
	d, root, saved := saveDialog(t, "report.txt", "exports/")
	d.saveName.SetText("exports/report.txt")
	if err := os.Rename(filepath.Join(root, "exports"), filepath.Join(root, "old")); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(root, later, later); err != nil {
		t.Fatal(err)
	}
	d.checkFolder()
	d.handleSaveTapped()
	if len(*saved) != 0 || d.saveHint.Text != "Folder “exports” doesn’t exist" || !d.open.Disabled() {
		t.Fatalf("Save should explain the missing folder, saved %v hint %q", *saved, d.saveHint.Text)
	}
}

// A typed path refused while its folder was missing becomes savable again
// once a watch reload sees the folder back.
func TestSave_TypedPathRecoversAfterTheFolderReturns(t *testing.T) {
	d, root, saved := saveDialog(t, "report.txt", "exports/")
	d.saveName.SetText("exports/report.txt")
	exports, old := filepath.Join(root, "exports"), filepath.Join(root, "old")
	if err := os.Rename(exports, old); err != nil {
		t.Fatal(err)
	}
	d.handleSaveTapped()
	if !d.open.Disabled() {
		t.Fatal("Save should refuse while the folder is missing")
	}
	if err := os.Rename(old, exports); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(root, later, later); err != nil {
		t.Fatal(err)
	}
	d.checkFolder()
	d.handleSaveTapped()
	if len(*saved) != 1 || (*saved)[0] != filepath.Join(exports, "report.txt") {
		t.Fatalf("Save should work again, saved %v (hint %q)", *saved, d.saveHint.Text)
	}
}

// A button that said Open must not save a file because the folder went
// away meanwhile: the press shows the new answer instead.
func TestSave_ChangedAnswerIsShownNotActedOn(t *testing.T) {
	d, root, saved := saveDialog(t, "report.txt", "drafts/")
	d.saveName.SetText("./drafts")
	if d.open.Text != "Open" {
		t.Fatalf("a folder name should offer Open, got %q", d.open.Text)
	}
	if err := os.Rename(filepath.Join(root, "drafts"), filepath.Join(root, "old")); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(root, later, later); err != nil {
		t.Fatal(err)
	}
	d.checkFolder()
	d.handleSaveTapped()
	if len(*saved) != 0 || d.open.Text != "Save" {
		t.Fatalf("the press should only update the button, saved %v button %q", *saved, d.open.Text)
	}
}

// Open on a folder name that went away before the listing noticed must not
// create a file of that name.
func TestSave_OpenOnAVanishedFolderCreatesNothing(t *testing.T) {
	d, root, saved := saveDialog(t, "report.txt", "drafts/")
	d.saveName.SetText("drafts")
	if err := os.Remove(filepath.Join(root, "drafts")); err != nil {
		t.Fatal(err)
	}
	d.handleSaveTapped()
	if len(*saved) != 0 || indexOfName(d, "drafts") >= 0 {
		t.Fatalf("nothing may be saved and the listing should drop drafts, saved %v", *saved)
	}
}
