package dialog

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	fyne "github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/lang"
)

// itemMenuHost builds the full context menu of a listed item. The dialog
// implements it; other pickers get fileItem's basic menu.
type itemMenuHost interface {
	itemMenu(e *fileEntry) *fyne.Menu
}

// itemMenu is the context menu of e. Its commands act on the selection when
// e is part of it (Copy Path copies every selected path), otherwise on e.
func (f *fileDialog) itemMenu(e *fileEntry) *fyne.Menu {
	targets := f.contextTargets(e.uri)
	var items []*fyne.MenuItem
	add := func(label string, action func()) *fyne.MenuItem {
		item := fyne.NewMenuItem(label, action)
		items = append(items, item)
		return item
	}

	switch {
	case e.isDir:
		add(lang.L("Open Folder"), func() { f.navigateToEntry(e) })
		if f.isFolderMode() {
			add(fmt.Sprintf(lang.L("Choose “%s”"), e.name), func() { f.chooseFolder(e.uri) })
		}
	case e.inert:
		// A file in a folder dialog: only its path and name can be copied.
	case f.isSaveMode():
		add(lang.L("Use This Name"), func() { f.useSaveName(e.name) })
	default:
		// Opens the selection, which e is part of; disabled when the
		// confirm button is (a mixed selection of files and folders).
		open := add(lang.L("Open"), f.confirm)
		open.Disabled = f.open == nil || f.open.Disabled()
	}
	if e.isPackage {
		// As in Finder: the package is one item, but its insides are a
		// folder that can still be browsed.
		add(lang.L("Show Package Contents"), func() { f.navigateTo(e.uri, loadRequest{}) })
	}
	if len(items) > 0 {
		items = append(items, fyne.NewMenuItemSeparator())
	}

	if f.allowMultiple && len(targets) > 1 {
		// Drops e from a group without losing the rest of it.
		add(lang.L("Deselect"), func() {
			if id := f.fileList.indexOf(e.key); id >= 0 {
				f.ToggleSelection(id)
			}
		})
	}
	copyPath := add(countLabel(len(targets), lang.L("Copy Path"), lang.L("Copy %d Paths")), func() { f.copyPaths(targets) })
	copyPath.Shortcut = shortcutFor(actCopy)
	add(countLabel(len(targets), lang.L("Copy Name"), lang.L("Copy %d Names")), func() { f.copyNames(targets) })
	return fyne.NewMenu("", items...)
}

// backgroundMenu is the context menu of the empty space around the items:
// what applies to the folder and how it is shown.
func (f *fileDialog) backgroundMenu() *fyne.Menu {
	var items []*fyne.MenuItem
	if f.isFolderMode() && f.dir != nil {
		dir := f.dir
		items = append(items,
			fyne.NewMenuItem(fmt.Sprintf(lang.L("Choose “%s”"), folderName(dir)), func() { f.chooseFolder(dir) }),
			fyne.NewMenuItemSeparator())
	}

	newFolder := fyne.NewMenuItem(lang.L("New Folder…"), f.showNewFolderDialog)
	newFolder.Shortcut = shortcutFor(actNewFolder)
	refresh := fyne.NewMenuItem(lang.L("Refresh"), f.reload)
	refresh.Shortcut = shortcutFor(actRefresh)

	sortBy := fyne.NewMenuItem(lang.L("Sort By"), nil)
	sortBy.ChildMenu = f.sortMenu()
	grid := fyne.NewMenuItem(lang.L("Grid"), func() { f.SetView(GridView) })
	grid.Checked, grid.Shortcut = f.view == GridView, shortcutFor(actGridView)
	list := fyne.NewMenuItem(lang.L("List"), func() { f.SetView(ListView) })
	list.Checked, list.Shortcut = f.view != GridView, shortcutFor(actListView)
	view := fyne.NewMenuItem(lang.L("View"), nil)
	view.ChildMenu = fyne.NewMenu("", grid, list)

	items = append(items, newFolder, refresh, fyne.NewMenuItemSeparator(),
		sortBy, view, f.hiddenMenuItem(), fyne.NewMenuItemSeparator())
	if f.allowMultiple {
		all := fyne.NewMenuItem(lang.L("Select All"), f.SelectAll)
		all.Shortcut = shortcutFor(actSelectAll)
		all.Disabled = len(f.fileList.filtered) == 0
		items = append(items, all)
	}
	if f.dir != nil {
		dir := f.dir
		items = append(items, fyne.NewMenuItem(lang.L("Copy Location"), func() { f.copyPaths([]fyne.URI{dir}) }))
	}
	return fyne.NewMenu("", items...)
}

// hiddenMenuItem toggles hidden files, checked while they are shown.
func (f *fileDialog) hiddenMenuItem() *fyne.MenuItem {
	item := fyne.NewMenuItem(lang.L("Show Hidden Files"), func() { f.setShowHidden(!f.showHidden) })
	item.Checked = f.showHidden
	item.Shortcut = shortcutFor(actToggleHidden)
	return item
}

// showBackgroundMenu opens the background menu at pos in obj (the list or
// grid). As in file managers, clicking beside the items deselects them.
func (f *fileDialog) showBackgroundMenu(pos fyne.Position, obj fyne.CanvasObject) {
	f.clearSelection()
	f.ShowMenu(f.backgroundMenu(), pos, obj)
}

// selectForMenu makes item id the subject of a context menu: a selected item
// keeps the selection it belongs to, any other becomes the only selection
// (as in every file manager). A save dialog's typed name is left alone; Use
// This Name takes the item's name explicitly.
func (f *fileDialog) selectForMenu(id int) {
	if id < 0 || id >= len(f.fileList.filtered) {
		return
	}
	u := f.fileList.filtered[id]
	if !f.IsSelected(u) {
		if f.isSaveMode() {
			f.revealChild(u.String())
			f.updateFooter()
		} else {
			f.Select(id)
		}
	}
	f.focusFileList(id)
}

// clearSelection deselects everything (a click beside the items).
func (f *fileDialog) clearSelection() {
	if len(f.selected) == 0 && f.anchorKey == "" {
		return
	}
	f.selected = make(map[string]fyne.URI)
	f.anchorKey = ""
	f.updateFooter()
	if f.fileList != nil {
		f.fileList.refreshSelection()
	}
}

// contextTargets is what a command on item u acts on: the whole selection
// when u is part of it, otherwise u alone.
func (f *fileDialog) contextTargets(u fyne.URI) []fyne.URI {
	if u != nil && !f.IsSelected(u) {
		return []fyne.URI{u}
	}
	return f.selectionInOrder()
}

// copyTargets is what Ctrl+C copies: the selection, or, when nothing is
// selected, the item under the keyboard cursor if the cursor is drawn (an
// unseen cursor, such as item 0 right after opening, copies nothing).
func (f *fileDialog) copyTargets() []fyne.URI {
	if sel := f.selectionInOrder(); len(sel) > 0 {
		return sel
	}
	if f.fileList == nil || !f.fileList.focusVisible {
		return nil
	}
	if k := f.fileList.cursorKey(); k != "" {
		return []fyne.URI{f.fileList.filtered[f.fileList.keyboardFocus]}
	}
	return nil
}

// selectionInOrder returns the selected items in the order they are shown.
func (f *fileDialog) selectionInOrder() []fyne.URI {
	if f.fileList == nil {
		return nil
	}
	var out []fyne.URI
	for _, u := range f.fileList.filtered {
		if _, ok := f.selected[u.String()]; ok {
			out = append(out, u)
		}
	}
	return out
}

// copyPaths puts the paths of us on the clipboard, one per line, in the
// platform's own form (backslashes on Windows), and confirms it briefly.
func (f *fileDialog) copyPaths(us []fyne.URI) {
	lines := make([]string, 0, len(us))
	for _, u := range us {
		if p := displayPath(u); p != "" {
			lines = append(lines, p)
		}
	}
	f.copyText(lines, lang.L("Path copied"), lang.L("%d paths copied"))
}

// copyNames puts the names of us on the clipboard, one per line.
func (f *fileDialog) copyNames(us []fyne.URI) {
	lines := make([]string, len(us))
	for i, u := range us {
		lines[i] = u.Name()
	}
	f.copyText(lines, lang.L("Name copied"), lang.L("%d names copied"))
}

func (f *fileDialog) copyText(lines []string, one, many string) {
	app := fyne.CurrentApp()
	if len(lines) == 0 || app == nil {
		return
	}
	app.Clipboard().SetContent(strings.Join(lines, lineBreak(runtime.GOOS)))
	if f.contentArea != nil {
		f.tips.flash(f.contentArea, countLabel(len(lines), one, many))
	}
}

// lineBreak separates the lines of copied text as goos's apps expect:
// Notepad and the console want CRLF on Windows.
func lineBreak(goos string) string {
	if goos == "windows" {
		return "\r\n"
	}
	return "\n"
}

// displayPath is u as the user would type it: a native path for local files,
// the URI otherwise.
func displayPath(u fyne.URI) string {
	if u.Scheme() == "file" && u.Path() != "" {
		return filepath.FromSlash(osPath(u))
	}
	return u.String()
}

// folderName is dir's name, or its path for a root ("/", "C:").
func folderName(dir fyne.URI) string {
	if name := dir.Name(); name != "" && name != "/" {
		return name
	}
	return displayPath(dir)
}

// countLabel picks one for a single item and formats many with n otherwise.
func countLabel(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

// chooseFolder returns u from a folder dialog. A folder that cannot be
// opened is reported instead, and the dialog stays.
func (f *fileDialog) chooseFolder(u fyne.URI) {
	l, err := fsLister(u)
	if err != nil {
		f.showBanner(cantOpenText(u.Name(), friendlyFSError(err)), nil)
		return
	}
	f.finishFolder(l)
}

// cantOpenText is the banner for a file or folder that could not be opened.
func cantOpenText(name, reason string) string {
	return fmt.Sprintf(lang.L("Can’t open “%s”: %s"), name, reason)
}

// finishFolder closes a folder dialog with dir as its result, remembering
// the folder shown for next time.
func (f *fileDialog) finishFolder(dir fyne.ListableURI) {
	f.rememberFolder(f.dir)
	f.finish(func() {
		if f.folderCallback != nil {
			f.folderCallback(dir, nil)
		}
	})
}

// useSaveName takes name as the save dialog's file name and puts the
// keyboard in the field with the stem selected, ready to edit or confirm.
func (f *fileDialog) useSaveName(name string) {
	if f.saveName == nil {
		return
	}
	f.saveName.SetText(name)
	f.focusSaveName()
}
