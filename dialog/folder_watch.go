package dialog

import (
	"os"
	"slices"
	"time"

	"github.com/alexballas/refyne/v2"
)

// folderWatchInterval is how often a shown local folder is checked for
// changes made outside the dialog (a file saved, deleted or renamed by
// another app). Zero turns the check off; tests do.
var folderWatchInterval = 2 * time.Second

// folderModTime is the modification time of the local folder dir, which
// changes when an entry is added, removed or renamed; zero for other
// schemes or on error.
func folderModTime(dir fyne.URI) time.Time {
	if dir == nil || dir.Scheme() != "file" {
		return time.Time{}
	}
	info, err := os.Stat(osPath(dir))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// startFolderWatch checks the shown folder every folderWatchInterval while
// the dialog is open, and reloads it (keeping selection and scroll) when it
// changed. Polling one stat is cheap and works the same on every platform
// and file system, network shares included.
func (f *fileDialog) startFolderWatch() {
	f.stopFolderWatch()
	f.checkingFolders = nil // checks stuck on a slow share are abandoned
	if folderWatchInterval <= 0 {
		return
	}
	stop := make(chan struct{})
	f.watchStop = stop
	go func() {
		t := time.NewTicker(folderWatchInterval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				fyne.Do(f.checkFolder)
			}
		}
	}()
}

func (f *fileDialog) stopFolderWatch() {
	if f.watchStop != nil {
		close(f.watchStop)
		f.watchStop = nil
	}
}

// checkFolder stats the shown folder off the UI thread (a share may be
// slow) and reloads it if it changed since it was listed. Nothing is
// checked while a listing or a previous check is running, or while the user
// is in the middle of something a reload would disturb.
func (f *fileDialog) checkFolder() {
	if !f.shown {
		return
	}
	if !f.parentOpen() {
		// The window the picker was shown over has been closed.
		f.stopFolderWatch()
		return
	}
	if f.busy() {
		return
	}
	dir, listed := f.dir, f.lastSnapshot.modTime
	if dir == nil || listed.IsZero() {
		return
	}
	// One check per folder at a time. A check stuck on a share that stopped
	// answering only blocks that folder: another folder gets its own.
	key := dir.String()
	if f.checkingFolders[key] {
		return
	}
	if f.checkingFolders == nil {
		f.checkingFolders = make(map[string]bool)
	}
	f.checkingFolders[key] = true
	checks, watch := f.checkingFolders, f.watchStop
	startAsync(func() {
		now := folderModTime(dir)
		fyne.Do(func() {
			delete(checks, key)
			if f.watchStop != watch {
				return // from a watch that has since stopped
			}
			if !f.shown || f.dir == nil || f.dir.String() != key || f.busy() || now.IsZero() || now.Equal(listed) {
				return
			}
			f.reloadWith(loadRequest{kind: loadReload, auto: true})
		})
	})
}

// busy reports whether a reload now would get in the user's way: a listing
// is running or failed, a path is being typed, a marquee is being dragged,
// or a menu or a dialog over the picker (New Folder, Replace File?) is open.
func (f *fileDialog) busy() bool {
	return f.loading || f.pendingDir != nil || f.lastLoadErr != nil ||
		f.activeMenu != nil || f.overlay != nil ||
		f.header != nil && f.header.locationActive ||
		f.fileList != nil && f.fileList.overlay != nil && f.fileList.overlay.dragging
}

// parentOpen reports whether the window the dialog is shown over is still
// open.
func (f *fileDialog) parentOpen() bool {
	app := fyne.CurrentApp()
	if f.parent == nil || app == nil {
		return true
	}
	return slices.Contains(app.Driver().AllWindows(), f.parent)
}
