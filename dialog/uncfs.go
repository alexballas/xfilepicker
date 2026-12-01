package dialog

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/storage/repository"
)

// Windows network paths (\\server\share\folder) become file URIs with the
// server as their authority ("file://server/share/folder"), which refyne's
// own file repository cannot list, read or write: it hands "/share/folder"
// to the os package. The fs* helpers below do the same jobs as their storage
// counterparts and go to the os package directly for those URIs, so network
// shares (a folder pinned to Quick Access, a typed \\server\share path) work
// like any other folder. Every other URI goes through storage unchanged.

// isUNC reports whether u is a Windows network path.
func isUNC(u fyne.URI) bool {
	return runtime.GOOS == "windows" && uncPath(u) != ""
}

// uncPath is u's network path with forward slashes ("//server/share/x"), or
// "" when u is no network path. refyne keeps the server as the authority
// only when it is a valid DNS host name; other server names (NetBIOS names
// with "_", WebDAV's "host@SSL", non-ASCII names) stay in the path, which
// then starts with "//". It does not check the OS: isUNC does.
func uncPath(u fyne.URI) string {
	switch {
	case u == nil || u.Scheme() != "file":
		return ""
	case u.Authority() != "":
		return "//" + u.Authority() + u.Path()
	case strings.HasPrefix(u.Path(), "//"):
		return u.Path()
	}
	return ""
}

// osPath is the path of a file URI as the os package needs it.
func osPath(u fyne.URI) string {
	if isUNC(u) {
		return filepath.FromSlash(uncPath(u))
	}
	return u.Path()
}

// errorBadNetpath is Windows' ERROR_BAD_NETPATH: the server of a network
// path did not answer (offline, off the VPN, or no such server).
const errorBadNetpath = syscall.Errno(53)

// isServerUnreachable reports whether err says a network path's server could
// not be reached. Go counts that error as fs.ErrNotExist, but the folder may
// well exist.
func isServerUnreachable(err error) bool {
	return runtime.GOOS == "windows" && errors.Is(err, errorBadNetpath)
}

// errServerUnreachable is a sidebar probe's answer for a network location
// whose server did not answer: the row is shown muted, not dropped.
var errServerUnreachable = errors.New("server not reachable")

// uncLister lists a network folder.
type uncLister struct{ fyne.URI }

func (l uncLister) List() ([]fyne.URI, error) {
	dir := osPath(l.URI)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]fyne.URI, len(entries))
	for i, e := range entries {
		out[i] = storage.NewFileURI(filepath.Join(dir, e.Name()))
	}
	return out, nil
}

// uncFile is an open file on a network share.
type uncFile struct {
	*os.File
	uri fyne.URI
}

func (f uncFile) URI() fyne.URI { return f.uri }

// fsLister is storage.ListerForURI.
func fsLister(u fyne.URI) (fyne.ListableURI, error) {
	if !isUNC(u) {
		return storage.ListerForURI(u)
	}
	if ok, err := fsCanList(u); !ok {
		if err == nil {
			err = errNotFolder
		}
		return nil, err
	}
	return uncLister{u}, nil
}

// fsCanList is storage.CanList.
func fsCanList(u fyne.URI) (bool, error) {
	if !isUNC(u) {
		return storage.CanList(u)
	}
	info, err := os.Stat(osPath(u))
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

// fsExists is storage.Exists.
func fsExists(u fyne.URI) (bool, error) {
	if !isUNC(u) {
		return storage.Exists(u)
	}
	_, err := os.Stat(osPath(u))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// fsReader is storage.Reader.
func fsReader(u fyne.URI) (fyne.URIReadCloser, error) {
	if !isUNC(u) {
		return storage.Reader(u)
	}
	f, err := os.Open(osPath(u))
	if err != nil {
		return nil, err
	}
	return uncFile{f, u}, nil
}

// fsWriter is storage.Writer.
func fsWriter(u fyne.URI) (fyne.URIWriteCloser, error) {
	if !isUNC(u) {
		return storage.Writer(u)
	}
	f, err := os.Create(osPath(u))
	if err != nil {
		return nil, err
	}
	return uncFile{f, u}, nil
}

// fsParent is storage.Parent. A share (\\server\share) is the top of a
// network path: the server itself cannot be listed.
func fsParent(u fyne.URI) (fyne.URI, error) {
	if !isUNC(u) {
		return storage.Parent(u)
	}
	parent, ok := uncParent(uncPath(u))
	if !ok {
		return nil, repository.ErrURIRoot
	}
	return storage.NewFileURI(filepath.FromSlash(parent)), nil
}

// uncParent is the parent of the network path p ("//server/share/x" gives
// "//server/share"); ok is false at the share or above.
func uncParent(p string) (parent string, ok bool) {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) <= 2 {
		return "", false
	}
	return "//" + strings.Join(parts[:len(parts)-1], "/"), true
}

// fsChild is storage.Child.
func fsChild(u fyne.URI, name string) (fyne.URI, error) {
	if !isUNC(u) {
		return storage.Child(u, name)
	}
	return storage.NewFileURI(filepath.Join(osPath(u), name)), nil
}

// fsCreateListable is storage.CreateListable.
func fsCreateListable(u fyne.URI) error {
	if !isUNC(u) {
		return storage.CreateListable(u)
	}
	return os.Mkdir(osPath(u), 0o755)
}
