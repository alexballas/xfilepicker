//go:build flatpak && !windows && !android && !ios && !wasm && !js

package dialog

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/alexballas/portal"
	"github.com/alexballas/portal/filechooser"
	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/driver"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
)

// resolveDocPortalURI works around a document-portal quirk: documents are
// deduplicated by inode, so picking a path that is another name (e.g. a
// symlink) for an already-exported document reuses the existing document ID,
// while the returned URI keeps the picked basename. The FUSE mount only
// exposes the originally registered basename, so the returned path does not
// exist. A document directory holds exactly one entry; when the returned
// path is missing, retry with that entry.
func resolveDocPortalURI(uri fyne.URI) fyne.URI {
	if uri == nil || uri.Scheme() != "file" {
		return uri
	}
	path := uri.Path()
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		return uri
	}
	docDir := filepath.Dir(path)
	if filepath.Base(filepath.Dir(docDir)) != "doc" {
		return uri
	}
	entries, err := os.ReadDir(docDir)
	if err != nil || len(entries) != 1 {
		return uri
	}
	return storage.NewFileURI(filepath.Join(docDir, entries[0].Name()))
}

func fileOpenOSOverride(f *fileDialog) bool {
	if _, ok := f.parent.(driver.NativeWindow); !ok {
		return false // Use the built-in dialog for windows without native support.
	}
	// deliver runs a result callback on the UI thread, then SetOnClosed's.
	deliver := func(fn func()) {
		fyne.Do(func() {
			fn()
			if f.onClosed != nil {
				f.onClosed()
			}
		})
	}
	accept := func(label string) string {
		if f.confirmText != "" {
			return f.confirmText
		}
		return label
	}

	if f.isSaveMode() {
		options := &filechooser.SaveFileOptions{
			AcceptLabel: accept(lang.L("Save")),
		}
		if f.dir != nil {
			options.CurrentFolder = f.dir.Path()
		}
		if f.defaultSaveName != "" {
			options.CurrentName = f.defaultSaveName
		}
		options.Filters, options.CurrentFilter = convertFilterForPortal(f.extensionFilter)
		windowHandle := windowHandleForPortal(f.parent)
		title := lang.L("Save File")
		if f.titleOverride != "" {
			title = f.titleOverride
		}

		go func() {
			writer, err := portalSave(windowHandle, title, options)
			deliver(func() {
				if f.saveCallback != nil {
					f.saveCallback(writer, err)
				}
			})
		}()
		return true
	}

	options := &filechooser.OpenFileOptions{
		AcceptLabel: accept(lang.L("Open")),
		Multiple:    f.allowMultiple,
		Directory:   f.isFolderMode(),
	}
	if f.dir != nil {
		options.CurrentFolder = f.dir.Path()
	}

	options.Filters, options.CurrentFilter = convertFilterForPortal(f.extensionFilter)
	windowHandle := windowHandleForPortal(f.parent)
	titleNoun := lang.L("File")
	if f.isFolderMode() {
		titleNoun = lang.L("Folder")
	}
	title := lang.L("Open") + " " + titleNoun
	if f.titleOverride != "" {
		title = f.titleOverride
	}

	folder := f.isFolderMode()
	go func() {
		uris, err := filechooser.OpenFile(windowHandle, title, options)
		picked := err == nil && len(uris) > 0
		if folder {
			var dir fyne.ListableURI
			if picked {
				dir, err = portalFolder(uris[0])
			}
			deliver(func() {
				if f.folderCallback != nil {
					f.folderCallback(dir, err)
				}
			})
			return
		}
		var readers []fyne.URIReadCloser
		if picked {
			readers, err = portalReaders(uris)
		}
		deliver(func() {
			if f.callback != nil {
				f.callback(readers, err)
			}
		})
	}()

	return true
}

// portalSave asks the portal for a save location and opens it for writing.
// A cancelled request returns nil and no error.
func portalSave(windowHandle, title string, options *filechooser.SaveFileOptions) (fyne.URIWriteCloser, error) {
	uris, err := filechooser.SaveFile(windowHandle, title, options)
	if err != nil || len(uris) == 0 {
		return nil, err
	}
	uri, err := storage.ParseURI(uris[0])
	if err != nil {
		return nil, err
	}
	return storage.Writer(uri)
}

// portalFolder turns the folder the portal returned into a lister.
func portalFolder(raw string) (fyne.ListableURI, error) {
	uri, err := storage.ParseURI(raw)
	if err != nil {
		return nil, err
	}
	return storage.ListerForURI(resolveDocPortalURI(uri))
}

// portalReaders opens every file the portal returned. If one fails, those
// already open are closed and only the error is returned.
func portalReaders(uris []string) ([]fyne.URIReadCloser, error) {
	readers := make([]fyne.URIReadCloser, 0, len(uris))
	for _, raw := range uris {
		uri, err := storage.ParseURI(raw)
		if err == nil {
			var r fyne.URIReadCloser
			if r, err = storage.Reader(resolveDocPortalURI(uri)); err == nil {
				readers = append(readers, r)
				continue
			}
		}
		for _, r := range readers {
			_ = r.Close()
		}
		return nil, err
	}
	return readers, nil
}

func windowHandleForPortal(window fyne.Window) string {
	native, ok := window.(driver.NativeWindow)
	if !ok {
		return ""
	}

	windowHandle := ""
	native.RunNative(func(context any) {
		if x11, ok := context.(driver.X11WindowContext); ok {
			windowHandle = portal.FormatX11WindowHandle(x11.WindowHandle)
		}
	})
	return windowHandle
}

func convertFilterForPortal(fyneFilter storage.FileFilter) (list []*filechooser.Filter, current *filechooser.Filter) {
	if fyneFilter == nil {
		return nil, nil
	}

	if filter, ok := fyneFilter.(*storage.ExtensionFileFilter); ok {
		rules := make([]filechooser.Rule, 0, 2*len(filter.Extensions))
		for _, ext := range filter.Extensions {
			lowercase := filechooser.Rule{Type: filechooser.GlobPattern, Pattern: "*" + strings.ToLower(ext)}
			uppercase := filechooser.Rule{Type: filechooser.GlobPattern, Pattern: "*" + strings.ToUpper(ext)}
			rules = append(rules, lowercase, uppercase)
		}
		name := formatFilterName(filter.Extensions, 3)
		converted := &filechooser.Filter{Name: name, Rules: rules}
		return []*filechooser.Filter{converted}, converted
	}

	if filter, ok := fyneFilter.(*storage.MimeTypeFileFilter); ok {
		rules := make([]filechooser.Rule, len(filter.MimeTypes))
		for i, mime := range filter.MimeTypes {
			rules[i] = filechooser.Rule{Type: filechooser.MIMEType, Pattern: mime}
		}
		name := formatFilterName(filter.MimeTypes, 3)
		converted := &filechooser.Filter{Name: name, Rules: rules}
		return []*filechooser.Filter{converted}, converted
	}

	return nil, nil
}

func formatFilterName(patterns []string, count int) string {
	if len(patterns) < count {
		count = len(patterns)
	}

	name := strings.Join(patterns[:count], ", ")
	if len(patterns) > count {
		name += "…"
	}
	return name
}
