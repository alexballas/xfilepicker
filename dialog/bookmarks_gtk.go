//go:build !windows && !darwin && !android && !ios && !js && !wasm

package dialog

import (
	"bufio"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// nativeBookmarks are the GTK bookmarks, shared by Nautilus, the GTK file
// chooser and most Linux and BSD file managers. Both the current and the
// legacy file are read; neither is ever changed.
func nativeBookmarks(home string) []bookmark {
	var out []bookmark
	for _, name := range []string{
		filepath.Join(configHome(home), "gtk-3.0", "bookmarks"),
		filepath.Join(home, ".gtk-bookmarks"),
	} {
		fh, err := os.Open(name)
		if err != nil {
			continue
		}
		out = append(out, parseGTKBookmarks(fh)...)
		_ = fh.Close()
	}
	return out
}

// parseGTKBookmarks parses lines of the form "file:///path/to/dir Label".
// The label is optional (bookmarkCandidates falls back to the folder's
// name), paths are
// percent-decoded, and anything that is not a local folder (smb://, sftp://
// and so on) is skipped.
func parseGTKBookmarks(r io.Reader) []bookmark {
	var out []bookmark
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		raw, label, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" || u.Path == "" {
			continue
		}
		out = append(out, bookmark{path: filepath.Clean(filepath.FromSlash(u.Path)), label: strings.TrimSpace(label)})
	}
	return out
}

// userDirs are the folders the XDG user-dirs file names (Desktop, Downloads,
// ... possibly localised or moved); it is empty where there is none.
func userDirs(home string) map[string]string {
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

// configHome is $XDG_CONFIG_HOME, or home/.config.
func configHome(home string) string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(home, ".config")
}
