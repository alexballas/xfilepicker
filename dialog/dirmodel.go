package dialog

import (
	"bytes"
	"cmp"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	fyne "github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/fancyfs"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
)

// fileEntry is everything the dialog needs to know about one listed item. It
// is filled in by the background listing goroutine, so sorting, filtering and
// rendering never touch the filesystem on the UI thread.
type fileEntry struct {
	uri fyne.URI
	key string // uri.String(), the selection key

	name  string
	lower string // strings.ToLower(name), for search matching
	ext   string // lowercased kind extension incl. the dot ("" for folders); see kindExtension

	isDir bool
	// isPackage marks a macOS package (an app, a Photos library, ...): a
	// folder on disk that Finder shows and opens as one item. It is listed as
	// a file (isDir false); "Show Package Contents" still opens it.
	isPackage  bool
	isLink     bool
	brokenLink bool // a symlink whose target is missing; treated as a file
	hidden     bool

	// inert marks a file listed by a folder dialog: shown, so the user can
	// tell the right folder by what is in it, but drawn muted and never
	// selected or opened.
	inert bool

	// unreadable is set on the UI thread when opening this folder failed, so
	// the item can be drawn as inaccessible.
	unreadable bool

	size    int64
	modTime time.Time
	hasInfo bool // size and modTime are known

	mimeMain string // "image", "text", ... picks the generic file icon; "" for unknown
	fancy    *fancyfs.FancyFolder
}

// listOptions are the visibility rules for a listing. They are captured on
// the UI thread before the listing goroutine starts.
type listOptions struct {
	showHidden  bool
	foldersOnly bool
	filter      storage.FileFilter
}

// dirSnapshot is the result of listing one folder.
type dirSnapshot struct {
	dir     fyne.ListableURI
	entries []*fileEntry // visible entries, unsorted

	total       int // everything in the folder
	hiddenCount int // hidden entries left out because showHidden is off
	filteredOut int // files left out by the file type filter
	// modTime is the local folder's modification time before it was read
	// (zero otherwise); a later one means entries changed (see
	// folder_watch.go).
	modTime time.Time
}

// listDirectory reads dir and classifies its children according to opts. It
// does blocking I/O and must run off the UI thread. dir may be a plain URI
// (for example a folder entry being opened); the lister is created here. When
// dir is already a lister, the returned snapshot names it even on error, so
// the failure can be shown in place.
func listDirectory(dir fyne.URI, opts listOptions) (snap dirSnapshot, err error) {
	lister, isLister := dir.(fyne.ListableURI)
	if isLister {
		snap.dir = lister
	}

	var all []*fileEntry
	snap.modTime = folderModTime(dir)
	if dir.Scheme() == "file" {
		// Reading first gives a precise error (permission, missing, not a
		// folder) that storage.ListerForURI would flatten.
		if all, err = readFileDir(osPath(dir)); err != nil {
			return snap, err
		}
	}
	if !isLister {
		if lister, err = fsLister(dir); err != nil {
			return snap, err
		}
		snap.dir = lister
	}
	if dir.Scheme() != "file" {
		if all, err = readListableDir(lister); err != nil {
			return snap, err
		}
	}

	snap.total = len(all)
	for _, e := range all {
		switch {
		case e.hidden && !opts.showHidden:
			snap.hiddenCount++
		case e.isDir:
			snap.entries = append(snap.entries, e)
		case opts.foldersOnly:
			// Folder mode shows files muted, for context; they are not
			// "filtered out".
			e.inert = true
			snap.entries = append(snap.entries, e)
		case opts.filter != nil && !opts.filter.Matches(filterURI(e)):
			snap.filteredOut++
		default:
			snap.entries = append(snap.entries, e)
		}
	}
	return snap, nil
}

// filterURI is the URI a file filter is asked about for e. refyne works out
// the MIME type of a file without a known extension by reading it through
// its own storage, which cannot reach network shares (see uncfs.go); there
// the type sniffed while listing answers instead.
func filterURI(e *fileEntry) fyne.URI {
	if !isUNC(e.uri) {
		return e.uri
	}
	return sniffedURI{e.uri, e.mimeMain}
}

// sniffedURI is a URI whose MIME type comes from the listing (see
// filterURI).
type sniffedURI struct {
	fyne.URI
	mimeMain string
}

// MimeType answers as refyne's URI.MimeType does: by extension, or else
// text/plain unless the first line is not UTF-8.
func (u sniffedURI) MimeType() string {
	t := mime.TypeByExtension(u.Extension())
	switch {
	case t != "":
	case u.mimeMain == "application":
		t = "application/octet-stream"
	default:
		t = "text/plain"
	}
	t, _, _ = strings.Cut(t, ";")
	return t
}

// readFileDir lists a local folder with one lstat per child (plus a stat for
// symlinks), building the URIs the same way refyne's file repository does.
func readFileDir(dirPath string) ([]*fileEntry, error) {
	dirents, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}

	entries := make([]*fileEntry, 0, len(dirents))
	for _, d := range dirents {
		childPath := listedChildPath(dirPath, d.Name())
		u := storage.NewFileURI(childPath)

		info, err := d.Info()
		if err != nil {
			// The child vanished between ReadDir and lstat: list it bare.
			entries = append(entries, newBareEntry(u, d.IsDir()))
			continue
		}
		entries = append(entries, entryFromLstat(u, childPath, info))
	}
	return entries, nil
}

// listedChildPath joins a local folder's slash-separated path and a child name
// the way the listing does, so a child's URI (and selection key) can be
// rebuilt elsewhere, for example for a folder the dialog has just created.
func listedChildPath(dirPath, name string) string {
	if strings.HasPrefix(dirPath, `\\`) {
		return filepath.Join(dirPath, name) // a network folder (see osPath)
	}
	childPath := path.Join(dirPath, name)
	if repaired, ok := repairListedUNCChildPath(dirPath, childPath, name); ok {
		return repaired
	}
	return childPath
}

// readListableDir lists a folder of a non-file scheme through the storage
// repository. No size or date metadata is available there.
func readListableDir(dir fyne.ListableURI) ([]*fileEntry, error) {
	children, err := dir.List()
	if err != nil {
		return nil, err
	}

	entries := make([]*fileEntry, 0, len(children))
	for _, u := range children {
		if repaired, ok := repairListedUNCChildPath(dir.Path(), u.Path(), u.Name()); ok {
			u = storage.NewFileURI(repaired)
		}
		isDir, _ := storage.CanList(u)
		e := newBareEntry(u, isDir)
		if !isDir {
			e.mimeMain, _, _ = strings.Cut(u.MimeType(), "/")
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// entryFromURI builds an entry for a single URI with synchronous I/O. It backs
// fileList.entry for URIs that did not come from listDirectory (setFiles in
// tests and custom pickers); the dialog itself always lists in the background.
func entryFromURI(u fyne.URI) *fileEntry {
	if u.Scheme() != "file" {
		isDir, _ := storage.CanList(u)
		return newBareEntry(u, isDir)
	}
	info, err := os.Lstat(osPath(u))
	if err != nil {
		return newBareEntry(u, false)
	}
	return entryFromLstat(u, osPath(u), info)
}

// newBareEntry builds an entry with names and kind but no metadata.
func newBareEntry(u fyne.URI, isDir bool) *fileEntry {
	name := u.Name()
	e := &fileEntry{
		uri:    u,
		key:    u.String(),
		name:   name,
		lower:  strings.ToLower(name),
		isDir:  isDir,
		hidden: isHidden(u),
	}
	e.ext = kindExtension(name, isDir)
	return e
}

// entryFromLstat completes an entry from the child's lstat info, following a
// link to describe its target.
func entryFromLstat(u fyne.URI, childPath string, info fs.FileInfo) *fileEntry {
	e := newBareEntry(u, info.IsDir())
	e.hidden = e.hidden || hasHiddenAttribute(info)

	if mayBeLink(info) {
		target, err := os.Stat(childPath)
		switch {
		case err != nil:
			e.isLink, e.brokenLink = true, true
			e.mimeMain = mimeMainType(u, "", nil)
			return e
		case info.Mode()&fs.ModeSymlink != 0 || target.IsDir() || target.Mode()&fs.ModeIrregular == 0:
			// Followed: a symlink, or a Windows junction (mount point),
			// whose target may itself be a cloud folder (ModeDir with
			// ModeIrregular). A cloud file placeholder is not a link:
			// os.Stat returns it as it is, and it stays as listed.
			e.isLink = true
			info = target
			e.isDir = info.IsDir()
			e.ext = kindExtension(e.name, e.isDir)
		}
	}

	e.size, e.modTime, e.hasInfo = info.Size(), info.ModTime(), true
	if e.isDir && isPackageAt(childPath, e.isLink) {
		e.isDir, e.isPackage = false, true
		e.ext = kindExtension(e.name, false)
		e.size = 0 // a folder's own size says nothing about its contents
		return e
	}
	if e.isDir {
		// Folder art: the XDG folder icons for children of home, and a
		// .background image in any folder. A few stats, so it lives here.
		// fancyfs looks through refyne's storage, which cannot reach network
		// shares (see uncfs.go): it would stat local paths instead.
		if !isUNC(u) {
			if fancy, err := fancyfs.DetailsForFolder(u); err == nil {
				e.fancy = fancy
			}
		}
		e.size = 0
		return e
	}
	e.mimeMain = mimeMainType(u, childPath, info)
	return e
}

// mayBeLink reports whether lstat info may describe a link to follow: a
// symlink, or an irregular file, which is how Go (1.23 and later) reports a
// Windows directory junction. A junction is not a folder to lstat either, so
// without following it would be listed as an empty file.
func mayBeLink(info fs.FileInfo) bool {
	m := info.Mode()
	return m&fs.ModeSymlink != 0 || m&fs.ModeIrregular != 0 && !info.IsDir()
}

// isPackageAt reports whether the folder at p is a package. A link is
// judged by its target, name included: a link called "Safari" to Safari.app
// is the app.
func isPackageAt(p string, isLink bool) bool {
	return isPackageDir(packagePath(p, isLink))
}

// packagePath is the folder to ask about being a package: a link's target,
// since a link itself is never one (/Applications/Safari.app links into the
// system volume on recent macOS).
func packagePath(p string, isLink bool) string {
	if isLink {
		if target, err := filepath.EvalSymlinks(p); err == nil {
			return target
		}
	}
	return p
}

// kindExtension returns the lowercased extension used to sort by kind,
// including the dot. Folders and dotfiles without a further extension have
// none, and common compressed tarballs keep both parts (".tar.gz").
func kindExtension(name string, isDir bool) string {
	if isDir {
		return ""
	}
	lower := strings.ToLower(name)
	ext := path.Ext(lower)
	if ext == "" || ext == lower {
		return ""
	}
	switch ext {
	case ".gz", ".bz2", ".xz", ".zst":
		if base := strings.TrimSuffix(lower, ext); strings.HasSuffix(base, ".tar") && base != ".tar" {
			return ".tar" + ext
		}
	}
	return ext
}

// mimeMainType returns the top-level MIME type of a file ("image", "text"...).
// Known extensions are resolved from the table; for the rest, a regular file's
// first line is sniffed the way refyne's URI.MimeType does, reading at most
// sniffLimit bytes. Non-regular files (FIFOs, devices) are never opened, as
// that could block.
func mimeMainType(u fyne.URI, filePath string, info fs.FileInfo) string {
	if t := mime.TypeByExtension(u.Extension()); t != "" {
		main, _, _ := strings.Cut(t, "/")
		return main
	}
	if info == nil || !info.Mode().IsRegular() {
		return ""
	}

	f, err := os.Open(filePath)
	if err != nil {
		return "text" // refyne's default when the content cannot be read
	}
	defer f.Close()

	const sniffLimit = 512
	buf := make([]byte, sniffLimit)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "text"
	}
	line := buf[:n]
	if i := bytes.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	} else {
		// The line may continue past the buffer: forgive a rune cut in half.
		for i := 1; i < utf8.UTFMax && len(line) > 0 && !utf8.Valid(line); i++ {
			line = line[:len(line)-1]
		}
	}
	if utf8.Valid(line) {
		return "text"
	}
	return "application"
}

// iconResource picks the generic icon for the entry from cached data, matching
// what widget.FileIcon would choose but without its per-refresh I/O.
func (e *fileEntry) iconResource() fyne.Resource {
	if e.isDir {
		return theme.FolderIcon()
	}
	switch e.mimeMain {
	case "application":
		return theme.Icon(theme.IconNameFileApplication)
	case "audio":
		return theme.Icon(theme.IconNameFileAudio)
	case "image":
		return theme.Icon(theme.IconNameFileImage)
	case "text":
		return theme.Icon(theme.IconNameFileText)
	case "video":
		return theme.Icon(theme.IconNameFileVideo)
	default:
		return theme.Icon(theme.IconNameFile)
	}
}

// entryIconURI hands widget.FileIcon a URI that already knows its icon.
// FileIcon checks fyne.URIWithIcon before anything else, so it skips the
// ListerForURI and MimeType calls (stat, open, read) it would otherwise make
// on every refresh. All other URI methods pass through unchanged.
type entryIconURI struct {
	fyne.URI
	entry *fileEntry
}

func (u entryIconURI) Icon() fyne.Resource {
	if u.entry.isDir {
		return u.entry.iconResource()
	}
	return kindIcon(u.entry)
}

// Extension feeds FileIcon's extension badge; folders get none, even when
// their name contains a dot.
func (u entryIconURI) Extension() string {
	if u.entry.isDir {
		return ""
	}
	return u.URI.Extension()
}

var _ fyne.URIWithIcon = entryIconURI{}

// naturalCompare orders names the way people expect: case-insensitively, with
// runs of digits compared by value ("file2" < "file10"). It returns -1, 0 or
// +1. Names equal under these rules compare as 0; callers break the tie.
func naturalCompare(a, b string) int {
	zeros := 0 // tie-break: fewer leading zeros first ("1" < "01")
	for a != "" && b != "" {
		ca, sa := utf8.DecodeRuneInString(a)
		cb, sb := utf8.DecodeRuneInString(b)
		if isASCIIDigit(ca) && isASCIIDigit(cb) {
			da, db := digitRun(a), digitRun(b)
			ta, tb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(ta) != len(tb) {
				return cmp.Compare(len(ta), len(tb))
			}
			if c := strings.Compare(ta, tb); c != 0 {
				return c
			}
			if zeros == 0 {
				zeros = cmp.Compare(len(da), len(db))
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if la, lb := unicode.ToLower(ca), unicode.ToLower(cb); la != lb {
			return cmp.Compare(la, lb)
		}
		a, b = a[sa:], b[sb:]
	}
	if a != "" || b != "" {
		return cmp.Compare(len(a), len(b))
	}
	return zeros
}

func isASCIIDigit(r rune) bool { return r >= '0' && r <= '9' }

func digitRun(s string) string {
	i := 0
	for i < len(s) && isASCIIDigit(rune(s[i])) {
		i++
	}
	return s[:i]
}

// isHidden reports whether a local file is hidden by the dot-prefix
// convention.
func isHidden(file fyne.URI) bool {
	if file.Scheme() != "file" {
		return false
	}
	name := filepath.Base(file.Path())
	return name[0] == '.'
}
