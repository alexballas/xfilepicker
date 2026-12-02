//go:build !windows && !darwin && !android && !ios && !js && !wasm

package dialog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGTKBookmarks(t *testing.T) {
	got := parseGTKBookmarks(strings.NewReader(strings.Join([]string{
		"file:///home/me/test test",
		"file:///home/me/My%20Projects",
		"file:///media/me/Backup/data Backup Secondary",
		"smb://192.168.1.8/users/ users on 192.168.1.8",
		"sftp://host/srv",
		"file://localhost/srv/www Web",
		"file://otherhost/srv/www",
		"",
		"   ",
		"not a uri at all",
		"file:///home/me/caf%C3%A9 ",
	}, "\n")))
	want := []bookmark{
		{"/home/me/test", "test"},
		{"/home/me/My Projects", ""},
		{"/media/me/Backup/data", "Backup Secondary"},
		{"/srv/www", "Web"},
		{"/home/me/café", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i].path != filepath.FromSlash(want[i].path) || got[i].label != want[i].label {
			t.Errorf("bookmark %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestNativeBookmarks_MergesBothFilesAndNeverWrites(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	write := func(path, content string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	gtk3 := filepath.Join(config, "gtk-3.0", "bookmarks")
	legacy := filepath.Join(home, ".gtk-bookmarks")
	write(gtk3, "file:///srv/a A\n")
	write(legacy, "file:///srv/b\n")
	before, _ := os.Stat(gtk3)

	got := nativeBookmarks(home)
	if len(got) != 2 || got[0].label != "A" || got[1].label != "" {
		t.Fatalf("got %+v", got)
	}
	if after, _ := os.Stat(gtk3); !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("the bookmarks file must never be written")
	}
}

func TestParseUserDirs(t *testing.T) {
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
