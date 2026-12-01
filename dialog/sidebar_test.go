package dialog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/theme"
)

// withSidebarSources makes the sidebar show exactly cands.
func withSidebarSources(t *testing.T, cands func() []placeCandidate) {
	t.Helper()
	orig := sidebarCandidates
	sidebarCandidates = func(string) []placeCandidate { return cands() }
	t.Cleanup(func() { sidebarCandidates = orig })
}

func place(kind sidebarRowKind, title, path string) placeCandidate {
	return placeCandidate{
		row:      sidebarRow{kind: kind, title: title, icon: theme.FolderIcon(), uri: storage.NewFileURI(path)},
		optional: true,
		probe:    probeFolder,
	}
}

// rowTitles lists the rows' titles, headers included.
func rowTitles(rows []sidebarRow) string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.title
	}
	return strings.Join(out, "|")
}

func rowIndex(t *testing.T, rows []sidebarRow, title string) int {
	t.Helper()
	for i, r := range rows {
		if r.kind != rowHeader && r.title == title {
			return i
		}
	}
	t.Fatalf("no %q row in %s", title, rowTitles(rows))
	return -1
}

func TestBuildSidebarRows_HeadsEachNonEmptySection(t *testing.T) {
	rows := buildSidebarRows([]sidebarRow{
		{kind: rowDevice, title: "Computer"},
		{kind: rowPlace, title: "Home"},
		{kind: rowDevice, title: "Backup"},
		{kind: rowPlace, title: "Music"},
	})
	if got, want := rowTitles(rows), "Places|Home|Music|Devices|Computer|Backup"; got != want {
		t.Fatalf("got %s, want %s (no Bookmarks header without bookmarks)", got, want)
	}

	rows = buildSidebarRows([]sidebarRow{{kind: rowBookmark, title: "Work"}, {kind: rowPlace, title: "Home"}})
	if got, want := rowTitles(rows), "Places|Home|Bookmarks|Work"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if len(buildSidebarRows(nil)) != 0 {
		t.Fatal("no rows, no headers")
	}
}

func TestActiveRowFor_PicksTheDeepestContainingRow(t *testing.T) {
	rows := buildSidebarRows([]sidebarRow{
		{kind: rowPlace, title: "Home", uri: storage.NewFileURI("/home/me")},
		{kind: rowPlace, title: "Pictures", uri: storage.NewFileURI("/home/me/Pictures")},
		{kind: rowBookmark, title: "Work", uri: storage.NewFileURI("/home/me/Pictures/work")},
		{kind: rowDevice, title: "Computer", uri: storage.NewFileURI("/")},
		{kind: rowDevice, title: "Backup", uri: storage.NewFileURI("/media/me/Backup")},
	})
	for _, tc := range []struct{ path, want string }{
		{"/home/me", "Home"},
		{"/home/me/Pictures", "Pictures"},
		{"/home/me/Pictures/2024/summer", "Pictures"},
		{"/home/me/Pictures/work/q3", "Work"},
		{"/home/me/Documents", "Home"},
		{"/home/meg", "Computer"}, // a name sharing a prefix is not inside
		{"/home/me/Pictures-old", "Home"},
		{"/media/me/Backup/photos", "Backup"},
		{"/etc", "Computer"},
		{"/", "Computer"},
	} {
		got := activeRowFor(rows, storage.NewFileURI(tc.path), "linux")
		if got < 0 || rows[got].title != tc.want {
			t.Errorf("%s: got row %d, want %s", tc.path, got, tc.want)
		}
	}
	if got := activeRowFor(rows, nil, "linux"); got != -1 {
		t.Fatalf("no folder, no active row; got %d", got)
	}
	ftp, _ := storage.ParseURI("ftp://host/home/me")
	if got := activeRowFor(rows, ftp, "linux"); got != -1 {
		t.Fatalf("another scheme never matches a local row; got %d", got)
	}
}

func TestActiveRowFor_WindowsIgnoresCase(t *testing.T) {
	rows := buildSidebarRows([]sidebarRow{
		{kind: rowPlace, title: "Home", uri: &stubURI{scheme: "file", path: "C:/Users/Me"}},
		{kind: rowDevice, title: "C:", uri: &stubURI{scheme: "file", path: "C:/"}},
		{kind: rowDevice, title: "D:", uri: &stubURI{scheme: "file", path: "D:/"}},
	})
	for _, tc := range []struct{ path, want string }{
		{"c:/users/me/Documents", "Home"},
		{"C:/Windows", "C:"},
		{"d:/", "D:"},
	} {
		got := activeRowFor(rows, &stubURI{scheme: "file", path: tc.path}, "windows")
		if got < 0 || rows[got].title != tc.want {
			t.Errorf("%s: got row %d, want %s", tc.path, got, tc.want)
		}
	}
}

// stubURI is a file URI with a fixed path, for paths of another platform.
type stubURI struct {
	fyne.URI
	scheme, path string
}

func (u *stubURI) Scheme() string    { return u.scheme }
func (u *stubURI) Path() string      { return u.path }
func (u *stubURI) Authority() string { return "" }
func (u *stubURI) String() string    { return u.scheme + "://" + u.path }

func TestParseUserDirs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("XDG user dirs are a freedesktop file; Windows uses Known Folders")
	}
	dirs := parseUserDirs(strings.NewReader(`# written by xdg-user-dirs-update
XDG_DESKTOP_DIR="$HOME/Desktop"
XDG_DOWNLOAD_DIR="$HOME/Téléchargements"
XDG_MUSIC_DIR="/srv/music"
XDG_VIDEOS_DIR="$HOME/"
XDG_TEMPLATES_DIR="relative/is/invalid"
  XDG_PICTURES_DIR = "$HOME/Bilder"
NOT_A_DIR="$HOME/x"
`), "/home/me")
	want := map[string]string{
		"DESKTOP":  "/home/me/Desktop",
		"DOWNLOAD": "/home/me/Téléchargements",
		"MUSIC":    "/srv/music",
		"VIDEOS":   "/home/me",
		"PICTURES": "/home/me/Bilder",
	}
	if len(dirs) != len(want) {
		t.Fatalf("got %v, want %v", dirs, want)
	}
	for k, v := range want {
		if dirs[k] != v {
			t.Errorf("%s: got %q, want %q", k, dirs[k], v)
		}
	}
}

func TestStandardFolderCandidates_FollowXDGAndFallBack(t *testing.T) {
	home := t.TempDir()
	in := func(name string) string { return filepath.Join(home, name) }
	cands := standardFolderCandidates(home, map[string]string{
		"DOWNLOAD": in("Téléchargements"), // localised: shown by its own name
		"PICTURES": in("Pictures"),
		"VIDEOS":   home,           // turned off: the usual folder, if any
		"MUSIC":    in("Pictures"), // shares a folder: shown once
	})
	if len(cands) != len(standardFolders())-1 {
		t.Errorf("a folder two keys share shows once, got %d rows", len(cands))
	}
	got := map[string]string{}
	for _, c := range cands {
		got[nativePath(c.row.uri)] = c.row.title
		if !c.optional || c.probe == nil {
			t.Errorf("%s must be checked and dropped when missing", c.row.title)
		}
	}
	for path, title := range map[string]string{
		in("Desktop"):         "Desktop",
		in("Téléchargements"): "Téléchargements",
		in("Pictures"):        "Pictures",
		in(videosName(t)):     videosName(t),
	} {
		if got[path] != title {
			t.Errorf("%s: got %q, want %q (all: %v)", path, got[path], title, got)
		}
	}
}

func videosName(t *testing.T) string {
	t.Helper()
	for _, sf := range standardFolders() {
		if sf.key == "VIDEOS" {
			return sf.name
		}
	}
	t.Fatal("no videos folder")
	return ""
}

func TestResolveSidebarRows_DropsMissingAndMutesFailures(t *testing.T) {
	root := makeTree(t, "here/", "file.txt")
	required := place(rowDevice, "Gone drive", filepath.Join(root, "nope"))
	required.optional = false
	cands := []placeCandidate{
		{row: sidebarRow{kind: rowPlace, title: "Home", uri: storage.NewFileURI(root), available: true}},
		place(rowPlace, "Here", filepath.Join(root, "here")),
		place(rowPlace, "Missing", filepath.Join(root, "missing")),
		place(rowBookmark, "A file", filepath.Join(root, "file.txt")),
		required,
	}
	var reports [][]sidebarRow
	resolveSidebarRows(cands, func(rows []sidebarRow, final bool) {
		if !final {
			t.Error("fast probes need no early report")
		}
		reports = append(reports, rows)
	})
	if len(reports) != 1 {
		t.Fatalf("one report expected, got %d", len(reports))
	}
	rows := reports[0]
	if got, want := rowTitles(rows), "Places|Home|Here|Devices|Gone drive"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if !rows[1].available || !rows[2].available || rows[4].available {
		t.Fatal("found folders are available; a required location that fails is shown muted")
	}
}

func TestResolveSidebarRows_SlowLocationsDoNotHoldTheRestBack(t *testing.T) {
	setProbeTimes(t, 20*time.Millisecond, 200*time.Millisecond)
	root := t.TempDir()
	slow := make(chan struct{})
	hung := make(chan struct{})
	t.Cleanup(func() { close(hung) })
	cands := []placeCandidate{
		place(rowPlace, "Fast", root),
		{row: sidebarRow{kind: rowDevice, title: "Slow", uri: storage.NewFileURI("/slow")}, probe: func(*sidebarRow) error { <-slow; return nil }},
		{row: sidebarRow{kind: rowDevice, title: "Hung", uri: storage.NewFileURI("/hung")}, probe: func(*sidebarRow) error { <-hung; return nil }},
	}

	type report struct {
		rows  []sidebarRow
		final bool
	}
	reports := make(chan report, 4)
	start := time.Now()
	go resolveSidebarRows(cands, func(rows []sidebarRow, final bool) { reports <- report{rows, final} })

	// A non-final first report with the slow rows still muted proves the fast
	// rows were reported before the slow ones answered (no wall-clock bound,
	// which flakes under -race on a loaded machine).
	first := <-reports
	if first.final {
		t.Fatal("the fast rows should be reported early, before the final report")
	}
	if got, want := rowTitles(first.rows), "Places|Fast|Devices|Slow|Hung"; got != want {
		t.Fatalf("got %s, want %s: the slow rows hold their places", got, want)
	}
	if !first.rows[1].available || first.rows[3].available || first.rows[4].available {
		t.Fatal("the slow rows are shown muted until they answer")
	}

	close(slow)
	last := <-reports
	if !last.final {
		t.Fatal("the second report is the last")
	}
	if !last.rows[3].available || last.rows[4].available {
		t.Fatal("the slow volume answered; the hung one stays muted after the timeout")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("a hung location must be abandoned at the timeout, took %v", d)
	}
}

func TestResolveSidebarRows_SlowBookmarkLookupDoesNotHoldTheRestBack(t *testing.T) {
	// The native bookmarks go through the shell or Launch Services, which can
	// stall on a network folder; they join the other rows when they answer.
	setProbeTimes(t, 20*time.Millisecond, 200*time.Millisecond)
	root := makeTree(t, "pin/")
	slow := make(chan struct{})
	hung := make(chan struct{})
	t.Cleanup(func() { close(hung) })
	cands := []placeCandidate{
		place(rowPlace, "Fast", root),
		{lookup: func() []placeCandidate {
			<-slow
			return []placeCandidate{place(rowBookmark, "Pin", filepath.Join(root, "pin"))}
		}},
		{lookup: func() []placeCandidate {
			<-hung
			return []placeCandidate{place(rowBookmark, "Never", root)}
		}},
	}

	type report struct {
		rows  []sidebarRow
		final bool
	}
	reports := make(chan report, 4)
	go resolveSidebarRows(cands, func(rows []sidebarRow, final bool) { reports <- report{rows, final} })

	first := <-reports
	if first.final || rowTitles(first.rows) != "Places|Fast" {
		t.Fatalf("the other rows come first, got %s (final=%v)", rowTitles(first.rows), first.final)
	}
	close(slow)
	last := <-reports
	if !last.final || rowTitles(last.rows) != "Places|Fast|Bookmarks|Pin" || !last.rows[3].available {
		t.Fatalf("the bookmarks found join, a hung lookup is abandoned: %s (final=%v)", rowTitles(last.rows), last.final)
	}
}

func TestBookmarkCandidates_SameShareOnTwoServers(t *testing.T) {
	cands := bookmarkCandidates([]bookmark{
		{path: "//nas1/media", label: "NAS1"},
		{path: "//nas2/media", label: "NAS2"},
		{path: "//nas1/media", label: "again"},
	}, map[string]bool{})
	var titles []string
	for _, c := range cands {
		titles = append(titles, c.row.title)
	}
	if strings.Join(titles, "|") != "NAS1|NAS2" {
		t.Fatalf("shares of the same name on different servers are different places, got %v", titles)
	}
}

func setProbeTimes(t *testing.T, first, timeout time.Duration) {
	t.Helper()
	of, ot := sidebarFirstReport, sidebarProbeTimeout
	sidebarFirstReport, sidebarProbeTimeout = first, timeout
	t.Cleanup(func() { sidebarFirstReport, sidebarProbeTimeout = of, ot })
}

func TestSidebar_OpeningNeverWaitsForAHungVolume(t *testing.T) {
	setProbeTimes(t, 10*time.Millisecond, 30*time.Millisecond)
	hung := make(chan struct{})
	t.Cleanup(func() { close(hung) })
	withSidebarSources(t, func() []placeCandidate {
		return []placeCandidate{{
			row:   sidebarRow{kind: rowDevice, title: "NAS", icon: theme.StorageIcon(), uri: storage.NewFileURI("/mnt/nas")},
			probe: func(*sidebarRow) error { <-hung; return nil },
		}}
	})
	var probes []func()
	orig := startSidebarProbe
	startSidebarProbe = func(fn func()) { probes = append(probes, fn) }
	t.Cleanup(func() { startSidebarProbe = orig })

	// The lookup is captured rather than run, so Show returning at all proves it
	// never waits for the hung volume. (No wall-clock assertion: under -race on
	// a loaded machine building the dialog alone can exceed any tight bound.)
	d, _ := openTreeDialog(t, openDialogModeFile, "a.txt")
	if len(probes) != 1 {
		t.Fatalf("Show should start one background lookup, started %d", len(probes))
	}
	for _, r := range d.sidebar.list.rows {
		if r.title == "NAS" {
			t.Fatal("the volume cannot be shown before it is looked up")
		}
	}

	probes[0]() // the lookup finishes later, with the volume still silent
	rows := d.sidebar.list.rows
	nas := rowIndex(t, rows, "NAS")
	if rows[nas].available {
		t.Fatal("a volume that does not answer is shown muted")
	}
	if img, ok := renderedIcon(t, d.sidebar.list.items[nas]).(*theme.ThemedResource); !ok || img.ColorName != theme.ColorNamePlaceHolder {
		t.Fatal("a muted row draws its icon muted too")
	}
}

func renderedIcon(t *testing.T, o fyne.CanvasObject) fyne.Resource {
	t.Helper()
	item, ok := o.(*sidebarItem)
	if !ok {
		t.Fatalf("not a location row: %T", o)
	}
	return test.WidgetRenderer(item).(*sidebarItemRenderer).icon.Resource
}

// sidebarDialog opens a dialog in root whose sidebar shows places under it:
// Home (root), Pictures (root/Pictures), a Work bookmark
// (root/Pictures/work) and Computer.
func sidebarDialog(t *testing.T) (*fileDialog, string) {
	t.Helper()
	var root string
	withSidebarSources(t, func() []placeCandidate {
		return []placeCandidate{
			{row: sidebarRow{kind: rowPlace, title: "Home", icon: theme.HomeIcon(), uri: storage.NewFileURI(root), available: true}},
			place(rowPlace, "Pictures", filepath.Join(root, "Pictures")),
			place(rowBookmark, "Work", filepath.Join(root, "Pictures", "work")),
			// The volume holding root: "/" on Unix, "C:\\" on Windows.
			{row: sidebarRow{kind: rowDevice, title: "Computer", icon: theme.ComputerIcon(), uri: storage.NewFileURI(filepath.VolumeName(root) + string(filepath.Separator)), available: true}},
		}
	})
	w := newTestWindow(t)
	root = makeTree(t, "Pictures/2024/", "Pictures/work/", "Documents/", "a.txt")
	d := NewFileOpen(closeReaders, w, true).(*fileDialog)
	showDialogAt(t, d, root)
	return d, root
}

func activeTitle(d *fileDialog) string {
	l := d.sidebar.list
	if l.active < 0 {
		return ""
	}
	return l.rows[l.active].title
}

func TestSidebar_ActiveRowTracksEveryNavigation(t *testing.T) {
	d, root := sidebarDialog(t)
	if got := rowTitles(d.sidebar.list.rows); got != "Places|Home|Pictures|Bookmarks|Work|Devices|Computer" {
		t.Fatalf("unexpected rows %s", got)
	}
	if activeTitle(d) != "Home" {
		t.Fatalf("in home, Home is active, got %q", activeTitle(d))
	}

	// Double-click into a folder below a place: its ancestor stays marked.
	d.navigateTo(storage.NewFileURI(filepath.Join(root, "Pictures", "2024")), loadRequest{})
	if activeTitle(d) != "Pictures" {
		t.Fatalf("inside Pictures/2024, Pictures is active, got %q", activeTitle(d))
	}
	d.navigateTo(storage.NewFileURI(filepath.Join(root, "Pictures", "work")), loadRequest{})
	if activeTitle(d) != "Work" {
		t.Fatalf("the deepest place wins, got %q", activeTitle(d))
	}
	// History and the path bar move it too.
	d.goBack()
	if activeTitle(d) != "Pictures" {
		t.Fatalf("Back returns the mark to Pictures, got %q", activeTitle(d))
	}
	d.goUp()
	d.goUp()
	if activeTitle(d) != "Home" {
		t.Fatalf("Up into home marks Home, got %q", activeTitle(d))
	}
	d.goUp()
	if activeTitle(d) != "Computer" {
		t.Fatalf("outside every place, Computer is active, got %q", activeTitle(d))
	}
}

func TestSidebar_ClickOpensAndHandsTheKeyboardToTheFiles(t *testing.T) {
	d, root := sidebarDialog(t)
	l := d.sidebar.list
	pics := rowIndex(t, l.rows, "Pictures")
	d.fileList.setFocusVisible(true) // the keyboard was used in the files before

	test.Tap(l.items[pics].(*sidebarItem))
	if nativePath(d.dir) != filepath.Join(root, "Pictures") || activeTitle(d) != "Pictures" {
		t.Fatalf("a click opens the place, in %s with %q marked", d.dir.Path(), activeTitle(d))
	}
	if d.focusCanvas().Focused() != activeView(d) {
		t.Fatal("after a click the keyboard is on the files")
	}
	if d.fileList.focusVisible {
		t.Fatal("a click shows no keyboard focus ring")
	}

	// Clicking the marked row again opens it afresh: the search is cleared.
	d.appendRuneToSearch('2')
	if d.searchEntry.Text != "2" {
		t.Fatal("setup: searching")
	}
	test.Tap(l.items[pics].(*sidebarItem))
	if d.searchEntry.Text != "" || len(d.fileList.filtered) != 2 {
		t.Fatalf("clicking the active row should reopen it, search %q, %d items", d.searchEntry.Text, len(d.fileList.filtered))
	}
}

func TestSidebar_HeadersAreNotTargets(t *testing.T) {
	d, _ := sidebarDialog(t)
	for i, r := range d.sidebar.list.rows {
		_, tappable := d.sidebar.list.items[i].(fyne.Tappable)
		if r.kind == rowHeader && tappable {
			t.Fatalf("header %q must not take clicks", r.title)
		}
		if r.kind != rowHeader && !tappable {
			t.Fatalf("row %q must take clicks", r.title)
		}
	}
	d.sidebar.activate(0, false) // a header, as a stray call would
	if activeTitle(d) != "Home" {
		t.Fatal("activating a header does nothing")
	}
}

func TestSidebar_KeyboardSkipsHeadersAndOpens(t *testing.T) {
	d, root := sidebarDialog(t)
	l := d.sidebar.list
	c := d.focusCanvas()
	c.Focus(l)
	if l.cursor != rowIndex(t, l.rows, "Home") {
		t.Fatalf("the cursor starts on the current place, at %d", l.cursor)
	}
	ring := func(id int) bool {
		return !test.WidgetRenderer(l.items[id].(*sidebarItem)).(*sidebarItemRenderer).ring.Hidden
	}
	if !ring(l.cursor) {
		t.Fatal("the focused cursor row shows the focus ring")
	}

	press := func(k fyne.KeyName) { l.TypedKey(&fyne.KeyEvent{Name: k}) }
	press(fyne.KeyDown)
	press(fyne.KeyDown) // over the Bookmarks header
	if got := l.rows[l.cursor].title; got != "Work" {
		t.Fatalf("Down should skip the header to Work, on %q", got)
	}
	press(fyne.KeyEnd)
	if got := l.rows[l.cursor].title; got != "Computer" {
		t.Fatalf("End goes to the last row, on %q", got)
	}
	press(fyne.KeyDown)
	if got := l.rows[l.cursor].title; got != "Computer" {
		t.Fatalf("Down at the end stays, on %q", got)
	}
	press(fyne.KeyHome)
	press(fyne.KeyUp)
	if got := l.rows[l.cursor].title; got != "Home" {
		t.Fatalf("Up at the top stays on the first row, not the header, on %q", got)
	}
	if nativePath(d.dir) != root {
		t.Fatal("moving the cursor does not navigate")
	}

	press(fyne.KeyDown)
	press(fyne.KeyReturn)
	if nativePath(d.dir) != filepath.Join(root, "Pictures") {
		t.Fatalf("Return opens the place under the cursor, in %s", d.dir.Path())
	}
	if c.Focused() != activeView(d) || ring(rowIndex(t, l.rows, "Pictures")) {
		t.Fatal("after opening, the keyboard moves to the files and the ring goes")
	}
	if !d.fileList.focusVisible {
		t.Fatal("opened from the keyboard, the files show where the keyboard is")
	}

	// Space opens too, and typing from the sidebar still searches.
	c.Focus(l)
	press(fyne.KeyUp)
	press(fyne.KeySpace)
	if nativePath(d.dir) != root {
		t.Fatalf("Space opens the place under the cursor, in %s", d.dir.Path())
	}
	c.Focus(l)
	l.TypedRune(' ') // the rune that follows Space's key event
	if d.searchEntry.Text != "" || c.Focused() != fyne.Focusable(l) {
		t.Fatalf("Space opens rows and never starts a search, got %q", d.searchEntry.Text)
	}
	l.TypedRune('d')
	if d.searchEntry.Text != "d" || c.Focused() != fyne.Focusable(d.searchEntry) {
		t.Fatalf("typing in the sidebar should search, got %q", d.searchEntry.Text)
	}
}

func TestSidebar_ClickOnEmptySpaceKeepsTheKeyboard(t *testing.T) {
	d, _ := sidebarDialog(t)
	c := d.focusCanvas()
	test.Tap(d.sidebar.list) // the click unfocuses the files first, as the driver does

	if c.Focused() != activeView(d) {
		t.Fatalf("a click below the rows hands the keyboard to the files, focused %T", c.Focused())
	}
}

func TestSidebar_NewRowsKeepTheCursorAndTheMark(t *testing.T) {
	d, root := sidebarDialog(t)
	l := d.sidebar.list
	d.navigateTo(storage.NewFileURI(filepath.Join(root, "Pictures", "2024")), loadRequest{})
	d.focusCanvas().Focus(l)
	l.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnd}) // Computer

	// A bookmark arrives ahead of everything (a slow lookup finishing).
	rows := append([]sidebarRow{{kind: rowBookmark, title: "Early", uri: storage.NewFileURI(filepath.Join(root, "Documents")), available: true}}, l.rows...)
	var plain []sidebarRow
	for _, r := range rows {
		if r.kind != rowHeader {
			plain = append(plain, r)
		}
	}
	d.sidebar.setRows(buildSidebarRows(plain))
	if activeTitle(d) != "Pictures" || l.rows[l.cursor].title != "Computer" {
		t.Fatalf("the mark and the cursor follow their rows, got %q and %q", activeTitle(d), l.rows[l.cursor].title)
	}
}

func TestSidebar_ReopenStartsFromTheLastRows(t *testing.T) {
	_, _ = sidebarDialog(t)
	home, _ := os.UserHomeDir()
	if sidebarMemo.home != home || rowTitles(sidebarMemo.rows) != "Places|Home|Pictures|Bookmarks|Work|Devices|Computer" {
		t.Fatalf("the finished lookup is remembered, got %s", rowTitles(sidebarMemo.rows))
	}

	// The next dialog shows them before its own lookup has run.
	orig := startSidebarProbe
	startSidebarProbe = func(func()) {}
	t.Cleanup(func() { startSidebarProbe = orig })
	d, _ := openTreeDialog(t, openDialogModeFile, "x/")
	if got := rowTitles(d.sidebar.list.rows); got != rowTitles(sidebarMemo.rows) {
		t.Fatalf("a reopened sidebar starts complete, got %s", got)
	}
}

func TestSidebar_PlacesMenuMirrorsTheSections(t *testing.T) {
	d, root := sidebarDialog(t)
	m := d.sidebar.placesMenu()
	var labels []string
	for _, item := range m.Items {
		if item.IsSeparator {
			labels = append(labels, "—")
			continue
		}
		labels = append(labels, item.Label)
	}
	if got, want := strings.Join(labels, "|"), "Home|Pictures|—|Work|—|Computer"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	findMenuItem(m, "Work").Action()
	if nativePath(d.dir) != filepath.Join(root, "Pictures", "work") || activeTitle(d) != "Work" {
		t.Fatalf("the menu opens the place, in %s", d.dir.Path())
	}
}

func TestSidebar_FollowsTheTheme(t *testing.T) {
	d, _ := sidebarDialog(t)
	l := d.sidebar.list
	r := test.WidgetRenderer(l).(*sidebarListRenderer)
	fyne.CurrentApp().Settings().SetTheme(theme.LightTheme()) //nolint:staticcheck
	l.Refresh()
	light := r.bg.FillColor
	fyne.CurrentApp().Settings().SetTheme(theme.DarkTheme()) //nolint:staticcheck
	l.Refresh()
	if r.bg.FillColor == light {
		t.Fatal("the tint should follow the theme")
	}
	active := test.WidgetRenderer(l.items[l.active].(*sidebarItem)).(*sidebarItemRenderer)
	if active.bg.FillColor != theme.Color(theme.ColorNameSelection) {
		t.Fatal("the active row is drawn in the current theme's selection colour")
	}
}

func TestProbeFolder(t *testing.T) {
	root := makeTree(t, "dir/", "file")
	probe := func(p string) error {
		r := sidebarRow{uri: storage.NewFileURI(filepath.Join(root, p))}
		return probeFolder(&r)
	}
	if err := probe("dir"); err != nil {
		t.Fatal(err)
	}
	if err := probe("file"); !errors.Is(err, errNotFolder) {
		t.Fatalf("a file is not a place: %v", err)
	}
	if err := probe("missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
}

func TestSidebar_TooltipShowsThePathAndAnyNameCutShort(t *testing.T) {
	d, root := sidebarDialog(t)
	l := d.sidebar.list
	long := "The long-term archive of everything from 2019"
	work := filepath.Join(root, "Pictures", "work")
	d.sidebar.setRows(buildSidebarRows([]sidebarRow{
		{kind: rowPlace, title: "Home", uri: storage.NewFileURI(root), available: true},
		{kind: rowBookmark, title: long, uri: storage.NewFileURI(work), available: true},
		{kind: rowDevice, title: "NAS", uri: storage.NewFileURI("/mnt/nas")},
	}))
	l.Resize(fyne.NewSize(minSidebarWidth, 400))

	hover := func(title string) (string, string) {
		item := l.items[rowIndex(t, l.rows, title)].(*sidebarItem)
		item.MouseIn(nil)
		defer item.MouseOut()
		return d.tips.label, d.tips.hint
	}
	if label, hint := hover("Home"); label != displayPath(storage.NewFileURI(root)) || hint != "" {
		t.Fatalf("a row's tooltip is its path, got %q / %q", label, hint)
	}
	if label, hint := hover(long); label != long || hint != displayPath(storage.NewFileURI(work)) {
		t.Fatalf("a name cut short shows in full beside the path, got %q / %q", label, hint)
	}
	if _, hint := hover("NAS"); hint != "Unavailable" {
		t.Fatalf("a muted row says why, got %q", hint)
	}
}

func TestSidebar_ActiveRowScrollsIntoView(t *testing.T) {
	d, root := sidebarDialog(t)
	l := d.sidebar.list
	var rows []sidebarRow
	for i := range 30 {
		rows = append(rows, sidebarRow{kind: rowBookmark, title: fmt.Sprint("Bookmark ", i), uri: storage.NewFileURI(filepath.Join(root, "b", fmt.Sprint(i))), available: true})
	}
	rows = append(rows, sidebarRow{kind: rowDevice, title: "Docs", uri: storage.NewFileURI(filepath.Join(root, "Documents")), available: true})
	d.sidebar.setRows(buildSidebarRows(rows))
	l.Resize(fyne.NewSize(200, 300))
	l.scroll.ScrollToOffset(fyne.NewPos(0, 0))

	d.navigateTo(storage.NewFileURI(filepath.Join(root, "Documents")), loadRequest{})
	docs := l.items[l.active]
	if activeTitle(d) != "Docs" {
		t.Fatalf("setup: Docs should be active, got %q", activeTitle(d))
	}
	if bottom := docs.Position().Y + docs.Size().Height; bottom > l.scroll.Offset.Y+l.scroll.Size().Height || l.scroll.Offset.Y == 0 {
		t.Fatalf("the active row (bottom %.0f) should be scrolled into the view (offset %.0f)", bottom, l.scroll.Offset.Y)
	}
}

func TestSidebar_RowsArrivingDuringAPickKeepItsMark(t *testing.T) {
	d, root := sidebarDialog(t)
	l := d.sidebar.list

	// Hold the listing, as a slow folder would.
	var pending []func()
	origStart := startAsync
	syncDirLoads = false
	startAsync = func(fn func()) { pending = append(pending, fn) }
	t.Cleanup(func() { syncDirLoads, startAsync = true, origStart })

	test.Tap(l.items[rowIndex(t, l.rows, "Pictures")].(*sidebarItem))
	d.sidebar.refresh() // the background lookup lands meanwhile
	if activeTitle(d) != "Pictures" {
		t.Fatalf("the pick stays marked while it loads, got %q", activeTitle(d))
	}
	if len(pending) != 1 {
		t.Fatalf("setup: one listing in flight, got %d", len(pending))
	}
	pending[0]()
	if nativePath(d.dir) != filepath.Join(root, "Pictures") || activeTitle(d) != "Pictures" {
		t.Fatalf("in %s with %q marked", d.dir.Path(), activeTitle(d))
	}
}

func TestSidebar_CollapsingHandsTheKeyboardToTheFiles(t *testing.T) {
	d, _ := sidebarDialog(t)
	c := d.focusCanvas()
	c.Focus(d.sidebar.list)
	d.header.setTier(tierTiny)
	if c.Focused() != activeView(d) {
		t.Fatalf("a hidden sidebar must not keep the keyboard, focused %T", c.Focused())
	}
}

func TestSidebar_TabStartsFromTheMarkAfterNavigatingElsewhere(t *testing.T) {
	d, root := sidebarDialog(t)
	l := d.sidebar.list
	c := d.focusCanvas()
	c.Focus(l)
	l.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnd}) // Computer, not opened
	d.fileList.focusActiveView(c)

	d.navigateTo(storage.NewFileURI(filepath.Join(root, "Pictures", "2024")), loadRequest{})
	c.Focus(l)
	if got := l.rows[l.cursor].title; got != "Pictures" {
		t.Fatalf("back in the sidebar, the cursor starts on the mark, on %q", got)
	}
}
