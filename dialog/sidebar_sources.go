package dialog

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/fancyfs"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
)

// startSidebarProbe runs the sidebar's background lookups. Tests run them
// inline (see TestMain), or hold them back to check the dialog never waits.
var startSidebarProbe = func(fn func()) { go fn() }

var (
	// sidebarFirstReport is how long the sidebar waits for slow locations
	// before showing the others; the slow ones are shown muted until they
	// answer.
	sidebarFirstReport = 150 * time.Millisecond
	// sidebarProbeTimeout is how long a location may take to answer before
	// it stays muted (a hung network mount).
	sidebarProbeTimeout = 1500 * time.Millisecond
)

// errNotFolder marks a location that exists but is not a folder.
var errNotFolder = errors.New("not a folder")

// placeCandidate is a sidebar location still to be checked on disk.
type placeCandidate struct {
	row sidebarRow
	// optional rows are dropped when their folder does not exist; the others
	// are shown muted.
	optional bool
	// probe checks the location off the UI thread, and may refine the row
	// (a drive's label, a custom folder icon). nil means there is nothing to
	// check.
	probe func(*sidebarRow) error
	// lookup, when set, makes this a group of locations found by a lookup
	// that may be slow (the native bookmarks go through the shell or Launch
	// Services, which can stall on a network folder): it runs off the UI
	// thread like a probe, and the locations it finds join the others. The
	// group has no row of its own.
	lookup func() []placeCandidate
}

// sidebarCandidates gathers every sidebar location, reading only small
// configuration files (XDG folders, the mount table); the bookmarks are
// looked up by resolveSidebarRows, as are the locations themselves. Tests
// replace it.
var sidebarCandidates = func(home string) []placeCandidate {
	var places []placeCandidate
	if home != "" {
		places = append(places, placeCandidate{row: homeRow(home)})
		places = append(places, standardFolderCandidates(home, userDirs(home))...)
	}
	places = append(places, appFilesCandidate()...)
	devices := deviceCandidates()

	var bookmarks []placeCandidate
	if home != "" {
		taken := map[string]bool{}
		for _, c := range slices.Concat(places, devices) {
			taken[placeKey(c.row.uri)] = true
		}
		bookmarks = append(bookmarks, placeCandidate{lookup: func() []placeCandidate {
			return bookmarkCandidates(nativeBookmarks(home), taken)
		}})
	}
	return slices.Concat(places, bookmarks, devices)
}

// resolveSidebarRows probes the candidates concurrently and reports the rows
// to show (headers included) through report. It reports once every probe
// (and lookup) has answered, or after sidebarFirstReport with the slow ones
// muted, and then again once they have answered or sidebarProbeTimeout has
// passed. The last report has final set. Probes that never answer are
// abandoned, as are the locations of a lookup that does not answer in time.
func resolveSidebarRows(cands []placeCandidate, report func(rows []sidebarRow, final bool)) {
	type outcome struct {
		i     int
		row   sidebarRow
		err   error
		found []placeCandidate // a lookup's locations
	}
	const (
		pending = iota
		ok
		gone
		failed
	)
	var (
		all     []placeCandidate
		state   []int
		rows    []sidebarRow
		waiting int
	)
	results := make(chan outcome)
	done := make(chan struct{})
	defer close(done) // abandoned probes drop their answer
	add := func(c placeCandidate) {
		i := len(all)
		all, rows = append(all, c), append(rows, c.row)
		var run func() outcome
		switch {
		case c.lookup != nil:
			state = append(state, gone) // a group has no row of its own
			run = func() outcome { return outcome{i: i, found: c.lookup()} }
		case c.probe != nil:
			state = append(state, pending)
			run = func() outcome {
				r := c.row
				err := c.probe(&r)
				return outcome{i: i, row: r, err: err}
			}
		default:
			state = append(state, ok)
			return
		}
		waiting++
		go func() {
			o := run()
			select {
			case results <- o:
			case <-done:
			}
		}()
	}
	for _, c := range cands {
		add(c)
	}

	snapshot := func() []sidebarRow {
		out := make([]sidebarRow, 0, len(rows))
		for i, r := range rows {
			if state[i] == gone && (all[i].optional || all[i].lookup != nil) {
				continue
			}
			r.available = state[i] == ok
			out = append(out, r)
		}
		return buildSidebarRows(out)
	}

	first := time.NewTimer(sidebarFirstReport)
	defer first.Stop()
	deadline := time.NewTimer(sidebarProbeTimeout)
	defer deadline.Stop()
	for waiting > 0 {
		select {
		case o := <-results:
			waiting--
			if all[o.i].lookup != nil {
				for _, c := range o.found {
					add(c)
				}
				continue
			}
			rows[o.i] = o.row
			switch {
			case o.err == nil:
				state[o.i] = ok
			case errors.Is(o.err, fs.ErrNotExist) || errors.Is(o.err, errNotFolder):
				state[o.i] = gone
			default:
				state[o.i] = failed
			}
		case <-first.C:
			report(snapshot(), false)
		case <-deadline.C:
			report(snapshot(), true)
			return
		}
	}
	report(snapshot(), true)
}

// probeFolder checks that the row's location is a folder.
func probeFolder(r *sidebarRow) error {
	info, err := os.Stat(osPath(r.uri))
	if isServerUnreachable(err) {
		return errServerUnreachable
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errNotFolder
	}
	return nil
}

// probeFolderIcon is probeFolder, and also gives the row the folder's custom
// icon (a .background.svg read by fancyfs), if it has one.
func probeFolderIcon(r *sidebarRow) error {
	if err := probeFolder(r); err != nil {
		return err
	}
	if isUNC(r.uri) {
		return nil // fancyfs cannot reach network shares (see uncfs.go)
	}
	if d, err := fancyfs.DetailsForFolder(r.uri); err == nil && d != nil && d.BackgroundResource != nil {
		r.icon = d.BackgroundResource
	}
	return nil
}

// standardFolder is one of the well-known folders in home, with its XDG
// user-dirs key.
type standardFolder struct {
	key, name string
	icon      func() fyne.Resource
}

func standardFolders() []standardFolder {
	videos := "Videos"
	if runtime.GOOS == "darwin" {
		videos = "Movies"
	}
	return []standardFolder{
		{"DESKTOP", "Desktop", theme.DesktopIcon},
		{"DOCUMENTS", "Documents", theme.DocumentIcon},
		{"DOWNLOAD", "Downloads", theme.DownloadIcon},
		{"MUSIC", "Music", theme.MediaMusicIcon},
		{"PICTURES", "Pictures", theme.MediaPhotoIcon},
		{"VIDEOS", videos, theme.MediaVideoIcon},
	}
}

// standardFolderCandidates are the well-known folders, where the XDG
// user-dirs (dirs) put them or else home/<Name>. A folder the user renamed
// or localised shows its own name, and two that share a folder show once.
// Those that do not exist are dropped.
func standardFolderCandidates(home string, dirs map[string]string) []placeCandidate {
	var out []placeCandidate
	seen := map[string]bool{}
	for _, sf := range standardFolders() {
		p, ok := dirs[sf.key]
		if !ok || p == filepath.Clean(home) {
			// Unset, or set to home itself (XDG's way of turning it off):
			// fall back to the usual folder, if there is one.
			p = filepath.Join(home, sf.name)
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		title := lang.L(sf.name)
		if base := filepath.Base(p); base != sf.name {
			title = base
		}
		out = append(out, placeCandidate{
			row:      sidebarRow{kind: rowPlace, title: title, icon: sf.icon(), uri: storage.NewFileURI(p)},
			optional: true,
			probe:    probeFolderIcon,
		})
	}
	return out
}

// configHome is $XDG_CONFIG_HOME, or home/.config.
func configHome(home string) string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(home, ".config")
}

// readUserDirs reads the XDG user-dirs file (see userDirs); it is empty
// where there is none.
func readUserDirs(home string) map[string]string {
	fh, err := os.Open(filepath.Join(configHome(home), "user-dirs.dirs"))
	if err != nil {
		return nil
	}
	defer fh.Close()
	return parseUserDirs(fh, home)
}

// parseUserDirs parses user-dirs.dirs lines such as
// XDG_DESKTOP_DIR="$HOME/Desktop" into {"DESKTOP": "/home/me/Desktop"}. As
// the spec says, values are either "$HOME/…" or absolute paths.
func parseUserDirs(r io.Reader, home string) map[string]string {
	dirs := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		k, v, found := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !found || strings.HasPrefix(line, "#") || !strings.HasPrefix(k, "XDG_") || !strings.HasSuffix(k, "_DIR") {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch {
		case v == "$HOME" || strings.HasPrefix(v, "$HOME/"):
			v = filepath.Join(home, strings.TrimPrefix(v, "$HOME"))
		case filepath.IsAbs(v):
			v = filepath.Clean(v)
		default:
			continue
		}
		dirs[strings.TrimSuffix(strings.TrimPrefix(k, "XDG_"), "_DIR")] = v
	}
	return dirs
}

// appFilesCandidate is the app's own Documents storage, shown when it holds
// files.
func appFilesCandidate() []placeCandidate {
	a := fyne.CurrentApp()
	if a == nil || a.UniqueID() == "testApp" || a.Storage() == nil {
		return nil
	}
	uri, err := storage.Child(a.Storage().RootURI(), "Documents")
	if err != nil {
		return nil
	}
	return []placeCandidate{{
		row:      sidebarRow{kind: rowPlace, title: lang.L("App Files"), icon: theme.FileApplicationIcon(), uri: uri},
		optional: true,
		probe: func(*sidebarRow) error {
			if len(a.Storage().List()) == 0 {
				return fs.ErrNotExist
			}
			return nil
		},
	}}
}
