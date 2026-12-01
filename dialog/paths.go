package dialog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
)

// expandUserPath expands a leading "~" (alone or followed by a separator)
// to the home folder, as a shell would. Environment variables are left
// alone: "$" is a legal file name character.
func expandUserPath(s string) string {
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			s = home + s[1:]
		}
	}
	return s
}

// resolveTypedPath turns what the user typed (in the location entry or the
// save name field) into a URI. Local paths may be absolute, relative to base
// or start with "~"; ".." is resolved. On Windows a bare drive ("D:") means
// its root, and a rooted path without a drive ("\Users") stays on base's
// drive. Text with a scheme ("sftp://…") is
// parsed as a URI. Other schemes resolve relative paths with storage.Child
// and storage.Parent and reject absolute ones.
func resolveTypedPath(base fyne.URI, s string) (fyne.URI, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("empty path")
	}
	if strings.Contains(s, "://") {
		return storage.ParseURI(s)
	}

	if base == nil || base.Scheme() == "file" {
		p := filepath.FromSlash(expandUserPath(s))
		if vol := filepath.VolumeName(p); vol != "" && vol == p {
			p += string(filepath.Separator) // "D:" is the drive's root
		}
		if !filepath.IsAbs(p) {
			switch {
			case base == nil:
				return nil, errors.New("relative path without a base folder")
			case isRooted(p):
				// "\Users" on Windows: rooted, but on no drive yet.
				p = filepath.VolumeName(filepath.FromSlash(osPath(base))) + p
			default:
				p = filepath.Join(filepath.FromSlash(osPath(base)), p)
			}
		}
		return storage.NewFileURI(filepath.Clean(p)), nil
	}

	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) {
		return nil, errors.New("absolute paths are not supported for this location")
	}
	target := base
	for _, part := range strings.Split(strings.ReplaceAll(s, `\`, "/"), "/") {
		var err error
		switch part {
		case "", ".":
			continue
		case "..":
			target, err = fsParent(target)
		default:
			target, err = fsChild(target, part)
		}
		if err != nil {
			return nil, err
		}
	}
	return target, nil
}

// isRooted reports whether p starts at a root separator.
func isRooted(p string) bool {
	return p != "" && os.IsPathSeparator(p[0])
}

// editablePath is the text the location entry starts with for u: the native
// path with a trailing separator, so the user can type a child name straight
// away, or the URI itself for other schemes.
func editablePath(u fyne.URI) string {
	if u == nil {
		return ""
	}
	if u.Scheme() != "file" {
		return u.String()
	}
	p := filepath.FromSlash(osPath(u))
	if !strings.HasSuffix(p, string(filepath.Separator)) {
		p += string(filepath.Separator)
	}
	return p
}
