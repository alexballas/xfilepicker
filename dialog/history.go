package dialog

import (
	"path/filepath"

	fyne "github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
)

// maxHistory bounds the Back list.
const maxHistory = 50

// navEntry is one folder in the navigation history and how it looked when
// the user left it, so Back and Forward return to the same place.
type navEntry struct {
	dir  fyne.URI
	view *viewState
}

// navHistory is the Back/Forward list. pos is the entry on screen.
type navHistory struct {
	entries []navEntry
	pos     int
}

func (h *navHistory) canBack() bool    { return h.pos > 0 }
func (h *navHistory) canForward() bool { return h.pos < len(h.entries)-1 }

func (h *navHistory) current() *navEntry {
	if h.pos < 0 || h.pos >= len(h.entries) {
		return nil
	}
	return &h.entries[h.pos]
}

// push records a visit to dir after the current entry, dropping the forward
// entries and the oldest ones beyond maxHistory. Revisiting the current
// folder (a reload, or clicking where you already are) adds nothing.
func (h *navHistory) push(dir fyne.URI) {
	if cur := h.current(); cur != nil && storage.EqualURI(cur.dir, dir) {
		return
	}
	if len(h.entries) > 0 {
		h.entries = h.entries[:h.pos+1]
	}
	h.entries = append(h.entries, navEntry{dir: dir})
	if over := len(h.entries) - maxHistory; over > 0 {
		h.entries = h.entries[over:]
	}
	h.pos = len(h.entries) - 1
}

// navigateTo opens dir as a new history entry. It is where every folder
// change the user asks for goes through (sidebar, path bar, double-click,
// Return on a folder, the location entry, SetLocation), so history and the
// navigation buttons stay right. History only changes once the folder has
// been listed: a navigation that fails leaves it untouched.
func (f *fileDialog) navigateTo(dir fyne.URI, req loadRequest) {
	if dir == nil {
		return
	}
	f.DismissMenu()
	req.kind = loadNavigate
	f.loadDir(dir, req)
}

// historyBase is the history position navigation starts from: the target of
// a Back or Forward still loading, so pressing Back twice quickly goes back
// two folders, or else the entry on screen.
func (f *fileDialog) historyBase() int {
	if f.pendingDir != nil && f.pendingReq.fromHistory {
		return f.pendingReq.histPos
	}
	return f.history.pos
}

// goBack returns to the previous folder, restoring its selection, keyboard
// cursor and scroll position.
func (f *fileDialog) goBack() { f.travel(f.historyBase() - 1) }

// goForward undoes goBack.
func (f *fileDialog) goForward() { f.travel(f.historyBase() + 1) }

func (f *fileDialog) travel(pos int) {
	if pos < 0 || pos >= len(f.history.entries) || pos == f.history.pos && f.pendingDir == nil {
		return
	}
	f.DismissMenu()
	if pos == f.history.pos {
		// Back to the folder still on screen (Back then Forward before the
		// listing came in): abandon the navigation rather than re-list it,
		// so the folder keeps its selection, cursor and scroll.
		f.cancelLoads()
		f.pendingDir, f.pendingReq = nil, loadRequest{}
		return
	}
	e := f.history.entries[pos]
	f.loadDir(e.dir, loadRequest{kind: loadNavigate, preserve: e.view, fromHistory: true, histPos: pos})
}

// parentOf returns dir's parent folder, or nil at the root. Local parents
// are cleaned: storage.Parent leaves a trailing slash, which would not match
// the same folder reached any other way (sidebar, history, path bar).
func parentOf(dir fyne.URI) fyne.URI {
	if dir == nil {
		return nil
	}
	parent, err := fsParent(dir)
	if err != nil || parent == nil || parent.String() == dir.String() {
		return nil
	}
	if parent.Scheme() == "file" {
		parent = storage.NewFileURI(filepath.Clean(filepath.FromSlash(osPath(parent))))
	}
	if parent.String() == dir.String() {
		return nil
	}
	return parent
}

// goUp opens the parent folder with the folder we came from selected,
// scrolled into view and under the keyboard cursor, as file managers do.
func (f *fileDialog) goUp() {
	if parent := parentOf(f.dir); parent != nil {
		f.navigateTo(parent, loadRequest{revealChild: f.dir.String()})
	}
}

// recordHistory updates the history once a navigation has been shown: a
// Back/Forward lands on its entry, anything else becomes a new entry. The
// state of the folder being left was saved by rememberView.
func (f *fileDialog) recordHistory(req loadRequest) {
	if req.kind != loadNavigate {
		return
	}
	if req.fromHistory {
		f.history.pos = req.histPos
	} else {
		f.history.push(f.dir)
	}
	f.updateNavButtons()
}

// rememberView saves how the folder on screen looks into its history entry,
// just before a navigation replaces it.
func (f *fileDialog) rememberView(req loadRequest) {
	if req.kind != loadNavigate || !f.listed || f.lastLoadErr != nil {
		return
	}
	if cur := f.history.current(); cur != nil && storage.EqualURI(cur.dir, f.dir) {
		cur.view = f.captureViewState()
	}
}

// updateNavButtons enables Back, Forward and Up when they can act.
func (f *fileDialog) updateNavButtons() {
	if f.header == nil {
		return
	}
	setEnabled(f.header.back, f.history.canBack())
	setEnabled(f.header.forward, f.history.canForward())
	setEnabled(f.header.up, parentOf(f.dir) != nil)
}

// setEnabled enables or disables b, skipping the refresh when it is already
// in that state.
func setEnabled(b fyne.Disableable, on bool) {
	if b.Disabled() == !on {
		return
	}
	if on {
		b.Enable()
	} else {
		b.Disable()
	}
}
