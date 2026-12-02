package dialog

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
)

// runMenuItem runs the action of menu's item labelled label.
func runMenuItem(t *testing.T, menu *fyne.Menu, label string) {
	t.Helper()
	if item := findMenuItem(menu, label); item != nil {
		item.Action()
		return
	}
	t.Fatalf("menu has no %q item", label)
}

func findMenuItem(menu *fyne.Menu, label string) *fyne.MenuItem {
	for _, item := range menu.Items {
		if item.Label == label {
			return item
		}
	}
	return nil
}

func segmentLabels(segs []pathSegment) []string {
	out := make([]string, len(segs))
	for i, s := range segs {
		out[i] = s.label
		if s.label == "" {
			out[i] = "[" + s.tip + "]"
		}
	}
	return out
}

func TestLocalSegments(t *testing.T) {
	for _, tc := range []struct {
		name, path, home, goos string
		labels                 []string
		lastPath               string
	}{
		{"inside home", "/home/u/a/b", "/home/u", "linux", []string{"Home", "a", "b"}, "/home/u/a/b"},
		{"home itself", "/home/u", "/home/u/", "linux", []string{"Home"}, "/home/u"},
		{"home prefix is not home", "/home/user2/x", "/home/u", "linux", []string{"[Computer]", "home", "user2", "x"}, "/home/user2/x"},
		{"outside home", "/etc/x", "/home/u", "linux", []string{"[Computer]", "etc", "x"}, "/etc/x"},
		{"root", "/", "/home/u", "linux", []string{"[Computer]"}, "/"},
		{"windows drive", "C:/Data/Reports", "C:/Users/u", "windows", []string{"C:", "Data", "Reports"}, "C:/Data/Reports"},
		{"windows drive root", "d:/", "C:/Users/u", "windows", []string{"D:"}, "d:/"},
		{"windows home ignores case", "c:/users/U/Documents", "C:/Users/u", "windows", []string{"Home", "Documents"}, "C:/Users/u/Documents"},
		{"windows unc", "//server/share/team/q3", "C:/Users/u", "windows", []string{`\\server\share`, "team", "q3"}, "//server/share/team/q3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			segs := localSegments(tc.path, tc.home, tc.goos)
			if got := segmentLabels(segs); strings.Join(got, "|") != strings.Join(tc.labels, "|") {
				t.Fatalf("labels %v, want %v", got, tc.labels)
			}
			if got := segs[len(segs)-1].path; got != tc.lastPath {
				t.Fatalf("last crumb opens %q, want %q", got, tc.lastPath)
			}
			if tc.goos == "windows" && len(segs) > 1 && segs[1].path != strings.TrimSuffix(segs[0].path, "/")+"/"+segs[1].label {
				t.Fatalf("child of the root should extend its path: %q, %q", segs[0].path, segs[1].path)
			}
		})
	}
}

func TestPathSegments_FileURIsWithoutIO(t *testing.T) {
	// A folder that does not exist still gets crumbs: they are built from
	// the path alone.
	u := storage.NewFileURI("/no/such/place")
	segs := pathSegments(u, "/home/u", "linux")
	if got := segmentLabels(segs); strings.Join(got, "|") != "[Computer]|no|such|place" {
		t.Fatalf("labels %v", got)
	}
	if segs[1].uri.String() != storage.NewFileURI("/no").String() || segs[3].uri.String() != u.String() {
		t.Fatalf("crumb URIs wrong: %v %v", segs[1].uri, segs[3].uri)
	}
}

func TestPathSegments_NetworkPathKeepsTheServer(t *testing.T) {
	// refyne puts the server of \\server\share\team\q3 in the authority, so
	// the path alone ("/share/team/q3") would lead the crumbs to the local
	// drive.
	u := storage.NewFileURI("//server/share/team/q3")
	if u.Authority() != "server" {
		t.Fatalf("expected the server as authority, got %q", u.Authority())
	}
	segs := pathSegments(u, "C:/Users/u", "windows")
	if got := segmentLabels(segs); strings.Join(got, "|") != `\\server\share|team|q3` {
		t.Fatalf("labels %v", got)
	}
	for _, s := range segs {
		if s.uri.Authority() != "server" {
			t.Fatalf("crumb %q leaves the share: %v", s.label, s.uri)
		}
	}
	if last := segs[len(segs)-1].uri; last.String() != u.String() {
		t.Fatalf("last crumb %v, want the folder shown %v", last, u)
	}
}

func TestFitCrumbs(t *testing.T) {
	widths := []float32{60, 40, 50, 70, 80} // Home a bb ccc current
	const sep, more = 10, 20
	all := float32(300 + 4*sep)
	for _, tc := range []struct {
		name     string
		avail    float32
		from, to int
		last     float32
	}{
		{"everything fits", all, 0, 0, 80},
		{"first ancestor goes first", all - 1, 1, 2, 80},
		{"then the next", 60 + sep + more + sep + 70 + sep + 80, 1, 3, 80},
		{"first and current only", 60 + sep + more + sep + 80, 1, 4, 80},
		{"only the current folder", more + sep + 80, 0, 4, 80},
		{"current folder truncated", more + sep + 50, 0, 4, 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fit := fitCrumbs(widths, sep, more, tc.avail)
			if fit.hideFrom != tc.from || fit.hideTo != tc.to || fit.lastWidth != tc.last {
				t.Fatalf("got hide [%d,%d) last %v, want [%d,%d) last %v", fit.hideFrom, fit.hideTo, fit.lastWidth, tc.from, tc.to, tc.last)
			}
		})
	}
	if fit := fitCrumbs([]float32{90}, sep, more, 50); fit.collapsed() || fit.lastWidth != 50 {
		t.Fatalf("a lone crumb truncates: %+v", fit)
	}
}

func TestBreadcrumb_CollapsesIntoMoreMenu(t *testing.T) {
	test.NewTempApp(t)
	var listed []pathSegment
	b := newBreadcrumb(nil, nil, func(segs []pathSegment, _ fyne.CanvasObject) { listed = segs }, nil)
	b.setDir(storage.NewFileURI("/alpha/bravo/charlie/delta/echo"))
	r := test.WidgetRenderer(b).(*breadcrumbRenderer)

	b.Resize(fyne.NewSize(2000, 36))
	if len(b.hidden) != 0 || len(r.Objects()) != 1+6+5 {
		t.Fatalf("a wide bar shows every crumb: hidden %d, objects %d", len(b.hidden), len(r.Objects()))
	}

	b.Resize(fyne.NewSize(200, 36))
	if len(b.hidden) == 0 {
		t.Fatal("a narrow bar should collapse ancestors")
	}
	current := r.crumbs[len(r.crumbs)-1]
	shown := map[fyne.CanvasObject]bool{}
	for _, o := range r.Objects() {
		shown[o] = true
	}
	if !shown[current] || !shown[r.more] {
		t.Fatal("the current folder and the … crumb must stay visible")
	}
	for _, c := range r.crumbs {
		if shown[c] && c.Position().X+c.Size().Width > 200 {
			t.Fatalf("crumb %q overflows the bar", c.seg.label)
		}
	}

	for _, c := range r.crumbs {
		if c.seg.label == "" && test.WidgetRenderer(c).(*crumbRenderer).text.Text != "" {
			t.Fatal("an icon-only crumb must not draw text")
		}
	}

	test.Tap(r.more)
	if len(listed) != len(b.hidden) || listed[0].label != b.hidden[len(b.hidden)-1].label {
		t.Fatalf("the … menu should list the hidden folders nearest first, got %v", segmentLabels(listed))
	}
}

func TestNavHistory(t *testing.T) {
	u := func(p string) fyne.URI { return storage.NewFileURI(p) }
	var h navHistory
	h.push(u("/a"))
	h.push(u("/a")) // revisiting the current folder adds nothing
	h.push(u("/b"))
	h.push(u("/c"))
	if len(h.entries) != 3 || h.pos != 2 || !h.canBack() || h.canForward() {
		t.Fatalf("after three visits: %d entries at %d", len(h.entries), h.pos)
	}
	h.pos = 0
	h.push(u("/d")) // drops the forward entries
	if len(h.entries) != 2 || h.entries[1].dir.Path() != "/d" || h.pos != 1 {
		t.Fatalf("a new visit should replace the forward entries: %+v", h.entries)
	}
	for i := 0; i < maxHistory+10; i++ {
		h.push(u("/n" + string(rune('a'+i%26)) + string(rune('a'+i/26))))
	}
	if len(h.entries) != maxHistory || h.pos != maxHistory-1 {
		t.Fatalf("history should be capped at %d, got %d at %d", maxHistory, len(h.entries), h.pos)
	}
}

// openTreeDialog shows an open dialog in root of a tree of names.
func openTreeDialog(t *testing.T, mode openDialogMode, names ...string) (*fileDialog, string) {
	t.Helper()
	w := newTestWindow(t)
	root := makeTree(t, names...)
	d := newDialogBase(w)
	d.mode = mode
	d.callback = closeReaders
	d.folderCallback = func(fyne.ListableURI, error) {}
	d.saveCallback = func(fyne.URIWriteCloser, error) {}
	d.loadPrefs()
	showDialogAt(t, d, root)
	return d, root
}

// activeView is the list or grid, whichever is showing.
func activeView(d *fileDialog) fyne.Focusable {
	if d.view == GridView {
		return d.fileList.grid
	}
	return d.fileList.list
}

func enterFolder(t *testing.T, d *fileDialog, name string) {
	t.Helper()
	id := indexOfName(d, name)
	if id < 0 {
		t.Fatalf("%s not listed in %s", name, d.dir.Path())
	}
	d.navigateToEntry(d.fileList.entry(d.fileList.filtered[id]))
}

func TestHistory_BackForwardRestoreWhereYouWere(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/x/", "b/", "c.txt", "d.txt")
	if !d.header.back.Disabled() || !d.header.forward.Disabled() || d.header.up.Disabled() {
		t.Fatal("a fresh dialog can only go up")
	}

	// Leave the root with d.txt selected; Back must bring that back.
	d.Select(indexOfName(d, "d.txt"))
	d.focusFileList(indexOfName(d, "d.txt"))
	enterFolder(t, d, "a")
	enterFolder(t, d, "x")
	if got := len(d.history.entries); got != 3 || d.history.pos != 2 || d.header.back.Disabled() {
		t.Fatalf("two folders deep: %d entries at %d", got, d.history.pos)
	}

	d.goBack()
	d.goBack()
	if nativePath(d.dir) != root || d.history.pos != 0 || d.header.forward.Disabled() {
		t.Fatalf("Back twice should return to the root, at %s pos %d", d.dir.Path(), d.history.pos)
	}
	key := d.fileList.filtered[indexOfName(d, "d.txt")].String()
	if len(d.selected) != 1 || d.selected[key] == nil || d.fileList.cursorKey() != key {
		t.Fatalf("Back should restore the selection and cursor on d.txt, got %v / %q", d.selected, d.fileList.cursorKey())
	}

	d.goForward()
	if filepath.Base(d.dir.Path()) != "a" || !d.history.canForward() {
		t.Fatalf("Forward should go to a with x still ahead, at %s", d.dir.Path())
	}
	enterFolder(t, d, "x")
	d.goBack()
	// A new visit from the middle of the history drops what was ahead.
	d.SetLocation(listerFor(t, filepath.Join(root, "b")))
	if d.history.canForward() || len(d.history.entries) != 3 {
		t.Fatalf("visiting b should replace the forward entries, got %d entries", len(d.history.entries))
	}
}

func TestHistory_FailedNavigationDoesNotPush(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	if runtime.GOOS == "windows" {
		t.Skip("file modes cannot deny access on Windows")
	}
	d, root := openTreeDialog(t, openDialogModeFile, "locked/", "ok/")
	locked := filepath.Join(root, "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	enterFolder(t, d, "locked")
	if nativePath(d.dir) != root || len(d.history.entries) != 1 || !d.header.back.Disabled() {
		t.Fatalf("a failed navigation must not move or grow the history: at %s, %d entries", d.dir.Path(), len(d.history.entries))
	}
}

func TestGoUp_RevealsTheFolderYouCameFrom(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeSave, "a/", "m/", "z/", "note.txt")
	d.SetFileName("keep.txt")
	enterFolder(t, d, "m")
	d.goUp()
	if nativePath(d.dir) != root {
		t.Fatalf("Up should open the parent, at %s", d.dir.Path())
	}
	id := indexOfName(d, "m")
	key := d.fileList.filtered[id].String()
	if len(d.selected) != 1 || d.selected[key] == nil || d.fileList.keyboardFocus != id {
		t.Fatalf("Up should select m and put the cursor on it: %v cursor %d", d.selected, d.fileList.keyboardFocus)
	}
	if d.saveName.Text != "keep.txt" {
		t.Fatalf("revealing m must not rename the save target, got %q", d.saveName.Text)
	}
	if !d.history.canBack() {
		t.Fatal("Up is a new history entry")
	}
}

func TestPathBar_ShowsCurrentFolderFromHome(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "Projects/site/")
	setHome(t, root)
	enterFolder(t, d, "Projects")
	enterFolder(t, d, "site")
	if got := segmentLabels(d.header.path.segs); strings.Join(got, "|") != "Home|Projects|site" {
		t.Fatalf("path bar %v", got)
	}

	// A crumb opens its folder.
	r := test.WidgetRenderer(d.header.path).(*breadcrumbRenderer)
	test.Tap(r.crumbs[0])
	if nativePath(d.dir) != root {
		t.Fatalf("the Home crumb should open home, at %s", d.dir.Path())
	}
	if d.focusCanvas().Focused() == nil {
		t.Fatal("a crumb click must leave the keyboard on the listing")
	}
}

func TestHeader_FitsAt640(t *testing.T) {
	a := test.NewTempApp(t)
	w := a.NewWindow("Test")
	w.Resize(fyne.NewSize(640, 520))
	root := makeTree(t, "a/")
	for _, mode := range []openDialogMode{openDialogModeFile, openDialogModeSave} {
		d := newDialogBase(w)
		d.mode = mode
		d.loadPrefs()
		showDialogAt(t, d, root)
		fyne.DoAndWait(func() {})
		if d.header.tier != tierCompact {
			t.Fatalf("a 640px dialog is compact, got tier %d", d.header.tier)
		}
		if got := d.header.path.Size().Width; got < 160 {
			t.Fatalf("mode %d: the path bar gets %.0fpx at 640, want at least 160", mode, got)
		}
		r := test.WidgetRenderer(d.header.path).(*breadcrumbRenderer)
		if current := r.crumbs[len(r.crumbs)-1]; current.truncated || !current.Visible() {
			t.Fatalf("mode %d: the current folder's name must show in full at 640", mode)
		}
		if d.header.searchBtn.Hidden || !d.header.title.Hidden {
			t.Fatal("compact: search folded into a button, title hidden")
		}
		d.Hide()
	}
}

// The full tier adds the title and a search box; it must only start where
// the path bar still has room beside them, or widening the dialog past the
// breakpoint would shrink the path bar.
func TestHeader_FullTierKeepsAUsablePathBar(t *testing.T) {
	a := test.NewTempApp(t)
	w := a.NewWindow("Test")
	w.Resize(fyne.NewSize(compactBelow+tierHysteresis+8, 520))
	root := makeTree(t, "a/")
	for _, mode := range []openDialogMode{openDialogModeFile, openDialogModeSave, openDialogModeFolder} {
		d := newDialogBase(w)
		d.mode = mode
		d.loadPrefs()
		showDialogAt(t, d, root)
		fyne.DoAndWait(func() {})
		if d.header.tier != tierFull {
			t.Fatalf("mode %d: expected the full tier at %.0fpx, got %d", mode, d.content.Size().Width, d.header.tier)
		}
		if got := d.header.path.Size().Width; got < 200 {
			t.Fatalf("mode %d: the path bar gets %.0fpx at the narrowest full tier, want at least 200", mode, got)
		}
		d.Hide()
	}
}

func TestLayoutTierFor(t *testing.T) {
	for _, tc := range []struct {
		width float32
		prev  layoutTier
		want  layoutTier
	}{
		{1100, tierFull, tierFull},
		{899, tierFull, tierCompact},
		{760, tierFull, tierCompact},
		{640, tierFull, tierCompact},
		{559, tierCompact, tierTiny},
		{565, tierTiny, tierTiny}, // just past the breakpoint: stays
		{580, tierTiny, tierCompact},
		{905, tierCompact, tierCompact},
		{920, tierCompact, tierFull},
		{300, tierFull, tierTiny},
	} {
		if got := layoutTierFor(tc.width, tc.prev); got != tc.want {
			t.Errorf("width %.0f from tier %d: got %d, want %d", tc.width, tc.prev, got, tc.want)
		}
	}
}

func TestTinyTier_CollapsesSidebarIntoPlacesMenu(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a/")
	d.header.setTier(tierTiny)
	if d.split.sidebar.Visible() || !d.header.places.Visible() {
		t.Fatal("tiny: sidebar hidden, Places button shown")
	}
	places, want := 0, 0
	for _, item := range d.sidebar.placesMenu().Items {
		if !item.IsSeparator {
			places++
		}
	}
	for _, r := range d.sidebar.list.rows {
		if r.navigable() {
			want++
		}
	}
	if places != want || want == 0 {
		t.Fatalf("the Places menu should list every place, got %d of %d", places, want)
	}
	if d.header.back.Visible() || d.header.sort.Visible() {
		t.Fatal("tiny: Back, Forward and the sort button make way for the path")
	}
	sortBy := findMenuItem(d.optionsMenu(), "Sort By")
	if sortBy == nil || sortBy.ChildMenu == nil || findMenuItem(sortBy.ChildMenu, "Size") == nil {
		t.Fatal("tiny: sorting moves into the ⋮ menu")
	}
	d.header.setTier(tierFull)
	if !d.split.sidebar.Visible() || d.header.places.Visible() || !d.header.back.Visible() || !d.header.sort.Visible() {
		t.Fatal("full: sidebar, navigation and sort back, Places button gone")
	}
	if findMenuItem(d.optionsMenu(), "Sort By") != nil {
		t.Fatal("full: the sort button has the sort menu")
	}
}

func TestShortcuts_WorkAfterAToolbarClick(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/x/")
	enterFolder(t, d, "a")
	enterFolder(t, d, "x")

	// Button.Tapped clears the focus; the toolbar hands it back to the view,
	// whose TypedShortcut forwards the dialog's shortcuts.
	test.Tap(d.header.up)
	c := d.focusCanvas()
	focused, ok := c.Focused().(fyne.Shortcutable)
	if !ok {
		t.Fatalf("after a toolbar click the listing should have the keyboard, got %T", c.Focused())
	}
	focused.TypedShortcut(shortcutFor(actBack))
	if filepath.Base(d.dir.Path()) != "x" {
		t.Fatalf("Back shortcut should return to x, at %s", d.dir.Path())
	}
	c.Focused().(fyne.Shortcutable).TypedShortcut(shortcutFor(actUp))
	c.Focused().(fyne.Shortcutable).TypedShortcut(shortcutFor(actUp))
	if nativePath(d.dir) != root {
		t.Fatalf("Up shortcut twice should reach the root, at %s", d.dir.Path())
	}

	c.Focused().(fyne.Shortcutable).TypedShortcut(shortcutFor(actLocation))
	if !d.header.locationActive || c.Focused() != d.header.location {
		t.Fatal("the location shortcut should open the location entry with the keyboard")
	}
	if got := d.header.location.SelectedText(); got != editablePath(d.dir) {
		t.Fatalf("the current path should be selected for replacing, got %q", got)
	}
}

func TestLocationEntry_TypingASlashStartsALocation(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/b/")
	d.focusFileList(0)
	activeView(d).(fyne.Shortcutable).TypedShortcut(&fyne.ShortcutCopy{}) // no-op, must not crash
	activeView(d).(interface{ TypedRune(rune) }).TypedRune('/')
	if !d.header.locationActive || d.header.location.Text != "/" || d.searchEntry.Text != "" {
		t.Fatalf("a leading / should start a location, entry %q search %q", d.header.location.Text, d.searchEntry.Text)
	}

	d.header.location.SetText(filepath.Join(root, "a", "b"))
	d.header.location.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if nativePath(d.dir) != filepath.Join(root, "a", "b") || d.header.locationActive {
		t.Fatalf("Return should open the folder and put the path bar back, at %s", d.dir.Path())
	}
	if d.focusCanvas().Focused() == d.header.location {
		t.Fatal("the keyboard should return to the listing")
	}
}

func TestLocationEntry_HomeRelativeAndErrors(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "docs/")
	setHome(t, root)
	d.showLocationEntry("")
	e := d.header.location

	e.SetText("~/nope")
	d.submitLocation(e.Text)
	if !d.header.locationActive || !d.tips.callout.visible() || d.tips.callout.text.Text != "No such file or folder" {
		t.Fatalf("a missing path keeps the entry open with an error, callout %q", d.tips.callout.text.Text)
	}
	e.TypedRune('x')
	if d.tips.callout.visible() {
		t.Fatal("editing the path clears the error")
	}

	e.SetText("~/docs")
	d.submitLocation(e.Text)
	if nativePath(d.dir) != filepath.Join(root, "docs") {
		t.Fatalf("~/docs should open docs, at %s", d.dir.Path())
	}

	d.showLocationEntry("")
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if d.header.locationActive || !d.header.path.Visible() {
		t.Fatal("Escape puts the path bar back")
	}
}

func TestLocationEntry_FilePathOpensOrNamesTheFile(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "sub/report.txt", "sub/other.txt")
	var got []string
	d.callback = func(rs []fyne.URIReadCloser, err error) {
		for _, r := range rs {
			got = append(got, r.URI().Name())
			_ = r.Close()
		}
	}
	d.showLocationEntry("")
	d.submitLocation(filepath.Join(root, "sub", "report.txt"))
	if len(got) != 1 || got[0] != "report.txt" {
		t.Fatalf("a typed file path should open that file, got %v", got)
	}

	s, root2 := openTreeDialog(t, openDialogModeSave, "sub/report.txt")
	s.showLocationEntry("")
	s.submitLocation(filepath.Join(root2, "sub", "report.txt"))
	if filepath.Base(s.dir.Path()) != "sub" || s.saveName.Text != "report.txt" {
		t.Fatalf("save mode: open the folder and take the name, at %s name %q", s.dir.Path(), s.saveName.Text)
	}
}

func TestSaveMode_RevealsTheFileTheNameWouldReplace(t *testing.T) {
	w := newTestWindow(t)
	root := makeTree(t, "a.txt", "report.txt", "z.txt")
	d := NewFileSave(func(fyne.URIWriteCloser, error) {}, w).(*fileDialog)
	d.SetFileName("report.txt")
	showDialogAt(t, d, root)
	id := indexOfName(d, "report.txt")
	if len(d.selected) != 1 || d.selected[d.fileList.filtered[id].String()] == nil || d.fileList.keyboardFocus != id {
		t.Fatalf("the existing report.txt should be selected and under the cursor, got %v", d.selected)
	}
	if d.saveName.Text != "report.txt" {
		t.Fatalf("the name stays as given, got %q", d.saveName.Text)
	}
}

func TestSaveTargetURI_ExpandsHome(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeSave, "elsewhere/")
	setHome(t, root)
	enterFolder(t, d, "elsewhere")
	u, err := d.saveTargetURI("~/out.txt")
	if err != nil || nativePath(u) != filepath.Join(root, "out.txt") {
		t.Fatalf("~/out.txt should land in home, got %v %v", u, err)
	}
}

func TestResolveTypedPath(t *testing.T) {
	// Paths are built natively so the cases hold on Windows ("C:\\...") too.
	top := t.TempDir()
	data := filepath.Join(top, "srv", "data")
	tmp := filepath.Join(top, "tmp")
	sep := string(filepath.Separator)
	base := storage.NewFileURI(data)
	home, _ := os.UserHomeDir()
	for _, tc := range []struct{ in, want string }{
		{"reports", filepath.Join(data, "reports")},
		{".." + sep + "etc" + sep + "x", filepath.Join(top, "srv", "etc", "x")},
		{tmp + sep, tmp},
		{"  " + filepath.Join(tmp, "a") + "  ", filepath.Join(tmp, "a")},
		// As Explorer's Copy as path puts it on the clipboard.
		{`"` + filepath.Join(tmp, "a") + `"`, filepath.Join(tmp, "a")},
		{"~", home},
		{"~/Music", filepath.Join(home, "Music")},
		{"cost$5.txt", filepath.Join(data, "cost$5.txt")},
	} {
		u, err := resolveTypedPath(base, tc.in)
		if err != nil || nativePath(u) != tc.want {
			t.Errorf("%q: got %v %v, want %s", tc.in, u, err, tc.want)
		}
	}
	if _, err := resolveTypedPath(base, "   "); err == nil {
		t.Error("an empty path is an error")
	}
	if got := editablePath(base); got != data+sep {
		t.Errorf("editable path %q", got)
	}
}

func TestSortMenu_DrivesTheOrderAndTheButton(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	if d.header.sort.Text != "Name ↑" {
		t.Fatalf("sort button %q", d.header.sort.Text)
	}
	runMenuItem(t, d.sortMenu(), "Size")
	if d.sortOrder != SortSizeDesc || d.header.sort.Text != "Size ↓" {
		t.Fatalf("Size starts largest first: %d %q", d.sortOrder, d.header.sort.Text)
	}
	if got := fyne.CurrentApp().Preferences().Int(sortOrderKey); got != int(SortSizeDesc) {
		t.Fatalf("the order is remembered, got %d", got)
	}
	runMenuItem(t, d.sortMenu(), "Size") // the active field again flips it
	if d.sortOrder != SortSizeAsc {
		t.Fatalf("re-picking Size should flip to smallest first, got %d", d.sortOrder)
	}
	menu := d.sortMenu()
	if !findMenuItem(menu, "Size").Checked || !findMenuItem(menu, "Smallest First").Checked || findMenuItem(menu, "Largest First").Checked {
		t.Fatal("the menu checks the active field and direction")
	}
	runMenuItem(t, menu, "Largest First")
	runMenuItem(t, d.sortMenu(), "Modified")
	if d.sortOrder != SortDateDesc || d.header.sort.Text != "Modified ↓" {
		t.Fatalf("Date starts newest first: %d %q", d.sortOrder, d.header.sort.Text)
	}
	runMenuItem(t, d.sortMenu(), "Folders First")
	if d.foldersFirst || d.fileList.foldersFirst {
		t.Fatal("Folders First toggles off")
	}
}

func TestOptionsMenu(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt", ".hidden")
	runMenuItem(t, d.optionsMenu(), "Show Hidden Files")
	if !d.showHidden || indexOfName(d, ".hidden") < 0 || !findMenuItem(d.optionsMenu(), "Show Hidden Files").Checked {
		t.Fatal("Show Hidden Files toggles and is checked")
	}
	if !findMenuItem(d.optionsMenu(), "Reset Zoom").Disabled {
		t.Fatal("Reset Zoom is disabled at the default zoom")
	}
	for i := 0; i < len(zoomLevels); i++ {
		runMenuItem(t, d.optionsMenu(), "Zoom In")
	}
	if m := d.optionsMenu(); !findMenuItem(m, "Zoom In").Disabled || findMenuItem(m, "Reset Zoom").Disabled {
		t.Fatal("Zoom In is disabled at the largest zoom")
	}
	runMenuItem(t, d.optionsMenu(), "Reset Zoom")
	if d.zoomLevel != defaultZoomLevelIndex {
		t.Fatalf("Reset Zoom returns to 100%%, got level %d", d.zoomLevel)
	}
	if findMenuItem(d.optionsMenu(), "New Folder…") == nil || d.header.newFolder != nil {
		t.Fatal("open mode has New Folder in the menu, not the toolbar")
	}
	s, _ := openTreeDialog(t, openDialogModeSave)
	if findMenuItem(s.optionsMenu(), "New Folder…") != nil || s.header.newFolder == nil {
		t.Fatal("save mode has a New Folder button instead")
	}
}

func TestViewToggle_ShowsTheCurrentView(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	d.SetView(GridView)
	if d.header.view.selected != 0 {
		t.Fatal("grid view selects the Grid segment")
	}
	test.Tap(d.header.view.segments[1])
	if d.view != ListView || d.header.view.selected != 1 {
		t.Fatal("tapping List switches to the list")
	}
	if d.focusCanvas().Focused() != d.fileList.list {
		t.Fatal("the list gets the keyboard after the toggle")
	}
}

func TestSearch_KeysMoveIntoTheResults(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "alpha/", "beta.txt", "bravo.txt")
	d.appendRuneToSearch('b')
	if !d.fileList.searchHint || d.header.clear.Hidden {
		t.Fatal("typing marks the top match and offers the clear button")
	}
	d.searchEntry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	if c := d.focusCanvas(); c.Focused() != activeView(d) || len(d.selected) != 1 || d.selected[d.fileList.filtered[0].String()] == nil {
		t.Fatal("Down should move to the results with the first match selected")
	}

	d.appendRuneToSearch('l') // "bl" matches nothing
	d.searchEntry.SetText("alp")
	d.searchEntry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if nativePath(d.dir) != filepath.Join(root, "alpha") {
		t.Fatalf("Return with a single folder match should open it, at %s", d.dir.Path())
	}
}

func TestCompactSearch_OpensInPlaceOfThePathBar(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	d.header.setTier(tierCompact)
	if d.header.search.Visible() || !d.header.searchBtn.Visible() {
		t.Fatal("compact: the search box folds into a button")
	}
	d.appendRuneToSearch('a')
	if !d.header.searchOpen || !d.header.search.Visible() || d.header.path.Visible() {
		t.Fatal("type-to-search opens the box in place of the path bar")
	}
	d.searchEntry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if d.header.searchOpen || !d.header.path.Visible() || !d.header.searchBtn.Visible() {
		t.Fatal("Escape folds it back")
	}
	test.Tap(d.header.searchBtn)
	if d.focusCanvas().Focused() != d.searchEntry || !d.header.search.Visible() {
		t.Fatal("the search button opens and focuses the box")
	}
}

func TestTooltip_AppearsAfterTheDelayAndHides(t *testing.T) {
	var pending func()
	orig := startTooltipTimer
	startTooltipTimer = func(_ time.Duration, fn func()) func() {
		pending = fn
		return func() { pending = nil }
	}
	t.Cleanup(func() { startTooltipTimer = orig })

	d, _ := openTreeDialog(t, openDialogModeFile, "a/")
	up := d.header.up
	up.MouseIn(&desktop.MouseEvent{})
	if d.tips.tip.visible() || pending == nil {
		t.Fatal("the tooltip waits for the delay")
	}
	pending()
	if !d.tips.tip.visible() || d.tips.tip.text.Text != "Parent Folder" || d.tips.tip.hint.Text != shortcutText(actUp) {
		t.Fatalf("tooltip %q %q", d.tips.tip.text.Text, d.tips.tip.hint.Text)
	}
	// The next control's tooltip shows at once while the first is fresh.
	up.MouseOut()
	d.header.more.MouseIn(&desktop.MouseEvent{})
	if !d.tips.tip.visible() || d.tips.tip.text.Text != "More Options" {
		t.Fatal("moving along the toolbar shows the next tooltip at once")
	}
	test.Tap(d.header.more)
	if d.tips.tip.visible() {
		t.Fatal("a click hides the tooltip")
	}
	for _, o := range d.tips.layer.Objects {
		if _, ok := o.(fyne.Tappable); ok {
			t.Fatal("the tooltip layer must never take clicks")
		}
	}
}

func TestSidebarDivider_DragsAndRemembersWidth(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a/")
	s := d.split
	start := s.sidebarWidth(s.box.Size().Width)
	s.handle.Dragged(&fyne.DragEvent{Dragged: fyne.Delta{DX: 40}})
	if got := s.sidebar.Size().Width; got != start+40 {
		t.Fatalf("dragging 40px right should widen the sidebar to %.0f, got %.0f", start+40, got)
	}
	s.handle.Dragged(&fyne.DragEvent{Dragged: fyne.Delta{DX: 1000}})
	s.handle.DragEnd()
	if s.width != maxSidebarWidth || fyne.CurrentApp().Preferences().Float(sidebarWidthKey) != maxSidebarWidth {
		t.Fatalf("the width is clamped and remembered, got %.0f", s.width)
	}
}

func TestShow_TwiceDoesNotChainKeyHooks(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a/")
	d.Show()
	// A second Show would make the hook call itself forever.
	d.parent.Canvas().OnTypedRune()('q')
	if d.searchEntry.Text != "q" {
		t.Fatalf("typing should reach the search once, got %q", d.searchEntry.Text)
	}
}

func TestFormatShortcut(t *testing.T) {
	if got := formatShortcut(fyne.KeyLeft, fyne.KeyModifierAlt, "linux"); got != "Alt+←" {
		t.Errorf("got %q", got)
	}
	if got := formatShortcut(fyne.KeyL, fyne.KeyModifierControl|fyne.KeyModifierShift, "windows"); got != "Ctrl+Shift+L" {
		t.Errorf("got %q", got)
	}
	if got := formatShortcut(fyne.KeyLeftBracket, fyne.KeyModifierSuper, "darwin"); got != "⌘[" {
		t.Errorf("got %q", got)
	}
	if runtime.GOOS != "darwin" && shortcutText(actBack) != "Alt+←" {
		t.Errorf("Back is Alt+← off macOS, got %q", shortcutText(actBack))
	}
}

func TestTabOrder_FollowsTheLayout(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a.txt")
	// A short, home-relative path keeps the search box out of its button
	// whatever the OS's temporary folder is.
	setHome(t, root)
	d.SetLocation(listerFor(t, root))
	c := d.focusCanvas()
	c.Focus(d.searchEntry)
	order := map[fyne.Focusable]int{}
	for i := 1; i < 40; i++ {
		c.FocusNext()
		if f := c.Focused(); f != nil {
			if _, seen := order[f]; seen {
				break
			}
			order[f] = i
		}
	}
	steps := []struct {
		name string
		obj  fyne.Focusable
	}{
		{"sort", d.header.sort}, {"more", d.header.more}, {"sidebar", d.sidebar.list},
		{"files", activeView(d)}, {"cancel", d.dismiss},
	}
	for i := 1; i < len(steps); i++ {
		a, b := steps[i-1], steps[i]
		if order[a.obj] == 0 || order[b.obj] == 0 || order[a.obj] > order[b.obj] {
			t.Fatalf("Tab should reach %s (%d) before %s (%d)", a.name, order[a.obj], b.name, order[b.obj])
		}
	}
	for _, f := range []fyne.Focusable{d.header.location} {
		if order[f] != 0 {
			t.Fatal("the hidden location entry is not a Tab stop")
		}
	}
}

func TestSidebar_PassesOtherShortcutsToTheCanvas(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/", "b.txt", "c.txt")
	d.allowMultiple = true
	c := d.focusCanvas()
	c.Focus(d.sidebar.list)

	// Select All works from the sidebar (the dialog handles it since P4;
	// before, it was registered on the canvas).
	d.sidebar.list.TypedShortcut(&fyne.ShortcutSelectAll{})
	if len(d.selected) != len(d.fileList.filtered) {
		t.Fatalf("Select All from the sidebar selected %d of %d", len(d.selected), len(d.fileList.filtered))
	}

	// The dialog's own shortcuts still run from there.
	d.sidebar.list.TypedShortcut(shortcutFor(actUp))
	if nativePath(d.dir) != filepath.Dir(root) {
		t.Fatalf("Up from the sidebar should open the parent, at %s", d.dir.Path())
	}

	// Anything else reaches the window canvas, as with a plain List.
	host := 0
	other := &desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierControl | fyne.KeyModifierAlt}
	d.parent.Canvas().AddShortcut(other, func(fyne.Shortcut) { host++ })
	d.sidebar.list.TypedShortcut(other)
	if host != 1 {
		t.Fatal("a shortcut the dialog does not use should reach the canvas")
	}
}

func TestViewToggle_ClickOnTheCurrentViewKeepsTheKeyboard(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	c := d.focusCanvas()
	selected := d.header.view.segments[d.header.view.selected]
	c.Unfocus() // a click on a non-focusable widget clears the focus
	test.Tap(selected)
	if c.Focused() == nil {
		t.Fatal("clicking the view that is already shown must hand the keyboard back to the listing")
	}
}

func TestNavigationShortcutFromTheLocationEntry_PutsThePathBarBack(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/")
	enterFolder(t, d, "a")
	d.showLocationEntry("")
	d.header.location.SetText("/half/typed")
	d.header.location.TypedShortcut(shortcutFor(actUp))
	if nativePath(d.dir) != root {
		t.Fatalf("Up from the location entry should open the parent, at %s", d.dir.Path())
	}
	if d.header.locationActive || !d.header.path.Visible() {
		t.Fatal("navigating must put the path bar back instead of leaving stale typed text")
	}
	if d.focusCanvas().Focused() == d.header.location || d.focusCanvas().Focused() == nil {
		t.Fatalf("the keyboard should move to the listing, got %T", d.focusCanvas().Focused())
	}
}

func TestLocationEntry_ReturnOnTheCurrentFolderKeepsTheView(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a.txt", "b.txt")
	id := indexOfName(d, "b.txt")
	d.Select(id)
	d.focusFileList(id)
	gen := d.loadGen

	d.showLocationEntry("")
	d.header.location.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if d.header.locationActive || nativePath(d.dir) != root {
		t.Fatal("Return on the unchanged path should just put the path bar back")
	}
	if d.loadGen != gen || len(d.selected) != 1 || d.fileList.keyboardFocus != id {
		t.Fatalf("the folder must not be re-entered: selection %v cursor %d", d.selected, d.fileList.keyboardFocus)
	}
}

// asyncLoads collects background listings instead of running them.
func asyncLoads(t *testing.T) *[]func() {
	t.Helper()
	var pending []func()
	origStart := startAsync
	startAsync = func(fn func()) { pending = append(pending, fn) }
	t.Cleanup(func() { startAsync = origStart })
	return &pending
}

func TestHistory_BackThenForwardBeforeListingKeepsTheFolder(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a/b/x1.txt", "a/b/x2.txt", "a/b/x3.txt")
	enterFolder(t, d, "a")
	enterFolder(t, d, "b")
	d.Select(indexOfName(d, "x3.txt"))
	key := d.fileList.filtered[indexOfName(d, "x3.txt")].String()

	pending := asyncLoads(t)
	d.goBack()
	d.goForward() // back where we are before a was even listed
	for _, fn := range *pending {
		fn()
	}
	if filepath.Base(d.dir.Path()) != "b" || d.history.pos != 2 {
		t.Fatalf("should stay in b at 2, in %s at %d", d.dir.Path(), d.history.pos)
	}
	if len(d.selected) != 1 || d.selected[key] == nil {
		t.Fatalf("b should keep its selection, got %v", d.selected)
	}
	if d.pendingDir != nil {
		t.Fatal("nothing should be left pending")
	}
}

func TestHistory_HideDuringBackResumesAsBack(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a/b/c/")
	enterFolder(t, d, "a")
	enterFolder(t, d, "b")
	enterFolder(t, d, "c")

	pending := asyncLoads(t)
	d.goBack()
	d.Hide()
	d.Show()
	for _, fn := range *pending {
		fn()
	}
	if filepath.Base(d.dir.Path()) != "b" || len(d.history.entries) != 4 || d.history.pos != 2 {
		t.Fatalf("Back should land on its entry: in %s, %d entries at %d", d.dir.Path(), len(d.history.entries), d.history.pos)
	}
	if !d.history.canForward() {
		t.Fatal("c should still be ahead")
	}
}

// A typed file path whose folder is still listing when the dialog closes is
// not opened on its own when the dialog is shown again.
func TestLocationEntry_HideDuringLoadDoesNotOpenLater(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "a/x.txt")
	opened := 0
	d.callback = func(rs []fyne.URIReadCloser, _ error) {
		for _, r := range rs {
			opened++
			_ = r.Close()
		}
	}
	pending := asyncLoads(t)
	d.finishLocation(storage.NewFileURI(filepath.Join(root, "a", "x.txt")), locationProbe{}, false, d.filterGen)
	d.Hide()
	d.Show()
	for _, fn := range *pending {
		fn()
	}
	if filepath.Base(d.dir.Path()) != "a" {
		t.Fatalf("the navigation should still resume, in %s", d.dir.Path())
	}
	if opened != 0 {
		t.Fatal("the abandoned open should not fire after Show")
	}
}

// Ctrl/Cmd+Enter in the location entry confirms what was typed, never the
// selection behind the entry.
func TestLocationEntry_ConfirmUsesTheTypedPath(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFolder, "a/b/")
	var chosen string
	d.folderCallback = func(l fyne.ListableURI, _ error) {
		if l != nil {
			chosen = nativePath(l)
		}
	}
	d.showLocationEntry("")
	d.header.location.SetText(filepath.Join(root, "a", "b"))
	d.header.location.TypedShortcut(cmdKey(fyne.KeyReturn, 0))
	if chosen != filepath.Join(root, "a", "b") {
		t.Fatalf("folder mode should choose the typed folder, got %q", chosen)
	}

	o, root2 := openTreeDialog(t, openDialogModeFile, "x.txt", "y.txt")
	var opened []string
	o.callback = func(rs []fyne.URIReadCloser, _ error) {
		for _, r := range rs {
			opened = append(opened, r.URI().Name())
			_ = r.Close()
		}
	}
	o.Select(indexOfName(o, "x.txt"))
	o.showLocationEntry("")
	o.header.location.SetText(filepath.Join(root2, "y.txt"))
	o.header.location.TypedShortcut(cmdKey(fyne.KeyReturn, 0))
	if len(opened) != 1 || opened[0] != "y.txt" {
		t.Fatalf("open mode should open the typed file, got %v", opened)
	}
}

// In a save dialog the location entry hands the keyboard back to the name
// field, so typing goes on editing the name rather than searching.
func TestLocationEntry_SaveModeReturnsToTheName(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeSave, "sub/")
	c := d.focusCanvas()
	d.focusSaveName()
	d.runAction(actLocation)
	d.header.location.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if c.Focused() != fyne.Focusable(d.saveName) {
		t.Fatalf("Escape should return to the name field, got %T", c.Focused())
	}

	d.runAction(actLocation)
	d.submitLocation(filepath.Join(root, "sub"))
	if filepath.Base(d.dir.Path()) != "sub" || c.Focused() != fyne.Focusable(d.saveName) {
		t.Fatalf("a typed folder should open with the name field focused, got %T in %s", c.Focused(), d.dir.Path())
	}
}

// A search box the user opened searches for what is typed, even a leading
// "~" or "/" (Office lock files start with "~$").
func TestSearchBox_LeadingTildeSearches(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "~$report.docx", "report.docx")
	d.focusSearch()
	d.searchEntry.TypedRune('~')
	d.searchEntry.TypedRune('$')
	if d.header.locationActive || d.searchEntry.Text != "~$" {
		t.Fatalf("the search box should search for ~$, location %v search %q", d.header.locationActive, d.searchEntry.Text)
	}
	if got := filteredNames(d); len(got) != 1 || got[0] != "~$report.docx" {
		t.Fatalf("got %v", got)
	}
}

// The sort button fits its new label after the sort changes, so a longer
// label does not run into the search box.
func TestSortButton_ResizesWithItsLabel(t *testing.T) {
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	d.SetView(ListView)
	d.sortFromHeader(sortByName, true)
	d.sortFromHeader(sortByDate, false)
	if got, want := d.header.sort.Size().Width, d.header.sort.MinSize().Width; got != want {
		t.Fatalf("sort button is %v wide, its label needs %v", got, want)
	}
}

// Widening the dialog never shows less of the path: the wide search box
// shrinks, the title gives way and the box folds into a button before
// folders collapse into "…".
func TestHeader_WiderNeverCollapsesMoreOfThePath(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFolder, "projects/client/assets/")
	// Inside home the path reads "Home › projects › …" whatever the OS's
	// temporary folder is (long on macOS and Windows).
	setHome(t, root)
	d.SetLocation(listerFor(t, filepath.Join(root, "projects", "client", "assets")))
	h := d.header
	prevHidden, prevRoom := -1, float32(0)
	for w := float32(700); w <= 1800; w += 10 {
		h.setTier(layoutTierFor(w, h.tier))
		h.box.Resize(fyne.NewSize(w, h.box.MinSize().Height))
		h.fit()
		hidden, room := len(h.path.hidden), h.path.Size().Width
		if prevHidden >= 0 && (hidden > prevHidden || hidden > 0 && room < prevRoom) {
			t.Fatalf("at %v the path hides %d folders in %v, %d in %v at %v", w, hidden, room, prevHidden, prevRoom, w-10)
		}
		prevHidden, prevRoom = hidden, room
	}
	if prevHidden != 0 || !h.title.Visible() || !h.search.Visible() {
		t.Fatalf("a wide dialog shows the whole path, the title and the search box: hidden %d title %v search %v nat %v", prevHidden, h.title.Visible(), h.search.Visible(), h.path.naturalWidth())
	}
}

// A typed path to a file the type filter does not show used to open its
// folder and silently do nothing; a typed hidden file is wanted and opens.
func TestLocationEntry_FilteredAndHiddenFiles(t *testing.T) {
	d, root := openTreeDialog(t, openDialogModeFile, "clip.png", "notes.txt", ".secret.png")
	d.showHidden = false
	d.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
	var got []string
	d.callback = func(rs []fyne.URIReadCloser, err error) {
		for _, r := range rs {
			got = append(got, r.URI().Name())
			_ = r.Close()
		}
	}

	d.showLocationEntry("")
	d.submitLocation(filepath.Join(root, "notes.txt"))
	if len(got) != 0 || !d.header.locationActive || !d.tips.callout.visible() ||
		d.tips.callout.text.Text != "“notes.txt” is not a file type this dialog opens" {
		t.Fatalf("a filtered file is explained, not opened: opened %v, callout %q", got, d.tips.callout.text.Text)
	}

	d.submitLocation(filepath.Join(root, ".secret.png"))
	if len(got) != 1 || got[0] != ".secret.png" {
		t.Fatalf("a typed hidden file opens, got %v", got)
	}
}

func TestUnquotePath(t *testing.T) {
	tt := []struct {
		in, goos, want string
	}{
		{`"C:\Users\al\My Videos"`, "windows", `C:\Users\al\My Videos`},
		{` "tree" `, "windows", "tree"},
		{`"/home/al/My Videos"`, "linux", "/home/al/My Videos"},
		{`"~/Music"`, "darwin", "~/Music"},
		// '"' is a legal name character outside Windows.
		{`"draft"`, "linux", `"draft"`},
		{`"`, "windows", `"`},
		{`a"b"`, "windows", `a"b"`},
	}
	for _, tc := range tt {
		t.Run(tc.goos+" "+tc.in, func(t *testing.T) {
			if got := unquotePathFor(tc.in, tc.goos); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
