//go:build android || ios

package dialog

import (
	"github.com/alexballas/refyne/v2"
	fynedialog "github.com/alexballas/refyne/v2/dialog"
)

// fileOpenOSOverride shows refyne's own dialog, which suits touch screens,
// carrying over the labels, the starting folder and the close callback.
func fileOpenOSOverride(f *fileDialog) bool {
	// refyne calls its close callback before the result one; run ours after
	// the app's callback instead, as the picker does.
	closed := func() {
		if f.onClosed != nil {
			f.onClosed()
		}
	}
	adopt := func(d *fynedialog.FileDialog) {
		if f.confirmText != "" {
			d.SetConfirmText(f.confirmText)
		}
		if f.dismissText != "" {
			d.SetDismissText(f.dismissText)
		}
		if f.titleOverride != "" {
			d.SetTitleText(f.titleOverride)
		}
		if f.locationExplicit && f.dir != nil {
			d.SetLocation(f.dir)
		}
	}
	if f.isSaveMode() {
		d := fynedialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
			fyne.Do(func() {
				if f.saveCallback != nil {
					f.saveCallback(writer, err)
				}
				closed()
			})
		}, f.parent)
		if f.extensionFilter != nil {
			d.SetFilter(f.extensionFilter)
		}
		if f.defaultSaveName != "" {
			d.SetFileName(f.defaultSaveName)
		}
		adopt(d)
		d.Show()
		return true
	}

	if f.isFolderMode() {
		d := fynedialog.NewFolderOpen(func(dir fyne.ListableURI, err error) {
			fyne.Do(func() {
				if f.folderCallback != nil {
					f.folderCallback(dir, err)
				}
				closed()
			})
		}, f.parent)
		adopt(d)
		d.Show()
		return true
	}

	d := fynedialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		var readers []fyne.URIReadCloser
		if reader != nil {
			readers = []fyne.URIReadCloser{reader}
		}
		fyne.Do(func() {
			if f.callback != nil {
				f.callback(readers, err)
			}
			closed()
		})
	}, f.parent)
	if f.extensionFilter != nil {
		d.SetFilter(f.extensionFilter)
	}
	adopt(d)
	d.Show()
	return true
}
