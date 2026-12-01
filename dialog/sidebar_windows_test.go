//go:build windows

package dialog

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexballas/refyne/v2/storage"
)

func TestDriveTitle_NamesDrivesLikeExplorer(t *testing.T) {
	for _, tc := range []struct {
		drive        string
		kind         uint32
		share, label string
		want         string
	}{
		{"C:", driveFixed, "", "", "Local Disk (C:)"},
		{"D:", driveFixed, "", "Games", "Games (D:)"},
		{"E:", driveRemovable, "", "", "USB Drive (E:)"},
		{"F:", driveCDROM, "", "", "CD Drive (F:)"},
		{"X:", driveRemote, `\\192.168.1.8\ReadyToPlay`, "", "ReadyToPlay (X:)"},
		{"Y:", driveRemote, `\\nas\media\films`, "", "films (Y:)"},
		{"Z:", 0, "", "", "Z:"},
	} {
		if got := driveTitle(tc.drive, tc.kind, tc.share, tc.label); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.drive, got, tc.want)
		}
	}
}

func TestUserDirs_ComeFromKnownFolders(t *testing.T) {
	dirs := userDirs("")
	for _, key := range []string{"DESKTOP", "DOCUMENTS", "DOWNLOAD"} {
		if _, err := os.Stat(dirs[key]); dirs[key] == "" || err != nil {
			t.Errorf("%s should be a real folder, got %q (%v)", key, dirs[key], err)
		}
	}
}

func TestSystemDriveHasAKindName(t *testing.T) {
	if got := driveTitle("C:", driveType(`C:\`), "", ""); got == "C:" {
		t.Fatalf("the system drive is named by its kind, got %q", got)
	}
}

// uncTree is a test tree reached through the administrative share of its
// drive (\\localhost\C$\...), skipping where that share is not available.
func uncTree(t *testing.T, names ...string) string {
	t.Helper()
	root := makeTree(t, names...)
	vol := filepath.VolumeName(root)
	unc := `\\localhost\` + strings.TrimSuffix(vol, ":") + "$" + strings.TrimPrefix(root, vol)
	if _, err := os.Stat(unc); err != nil {
		t.Skipf("no administrative share: %v", err)
	}
	return unc
}

func TestUNC_ListsReadsAndNavigates(t *testing.T) {
	unc := uncTree(t, "docs/", "notes.txt")
	u := storage.NewFileURI(unc)
	if !isUNC(u) || osPath(u) != unc {
		t.Fatalf("%s should round-trip to its network path, got %q", u, osPath(u))
	}

	l, err := fsLister(u)
	if err != nil {
		t.Fatalf("a network folder can be listed: %v", err)
	}
	kids, err := l.List()
	if err != nil || len(kids) != 2 {
		t.Fatalf("listing: %v %v", kids, err)
	}
	snap, err := listDirectory(u, listOptions{})
	if err != nil || len(snap.entries) != 2 || !isUNC(snap.entries[0].uri) {
		t.Fatalf("the dialog's listing keeps network URIs, got %v %v", snap.entries, err)
	}

	notes, _ := fsChild(u, "notes.txt")
	r, err := fsReader(notes)
	if err != nil {
		t.Fatalf("a file on a share can be opened: %v", err)
	}
	if b, _ := io.ReadAll(r); string(b) != "x" { // makeTree's content
		t.Fatalf("read %q", b)
	}
	_ = r.Close()

	docs, _ := fsChild(u, "docs")
	if up, err := fsParent(docs); err != nil || osPath(up) != unc {
		t.Fatalf("Up from a network folder goes to its parent, got %v %v", up, err)
	}
	made, _ := fsChild(u, "made")
	if err := fsCreateListable(made); err != nil {
		t.Fatalf("New Folder on a share: %v", err)
	}
	if ok, _ := fsCanList(made); !ok {
		t.Fatal("the new folder is listable")
	}
}

func TestUNC_ServerNamesOutsideDNSStayOnTheShare(t *testing.T) {
	// refyne leaves these servers in the URI's path, not its authority; Up
	// must still stay on the share and stop there, never reach the local
	// drive.
	for _, tc := range []struct{ dir, parent string }{
		{`\\my_server\share\x`, `\\my_server\share`},
		{`\\tenant.sharepoint.com@SSL\DavWWWRoot\x`, `\\tenant.sharepoint.com@SSL\DavWWWRoot`},
		{`\\nas\share\x`, `\\nas\share`},
	} {
		u := storage.NewFileURI(tc.dir)
		if !isUNC(u) || osPath(u) != tc.dir {
			t.Fatalf("%s: network %v, os path %q", tc.dir, isUNC(u), osPath(u))
		}
		up := parentOf(u)
		if up == nil || osPath(up) != tc.parent {
			t.Fatalf("parent of %s: %v, want %s", tc.dir, up, tc.parent)
		}
		if top := parentOf(up); top != nil {
			t.Fatalf("%s is the top of the network path, got parent %v", tc.parent, top)
		}
	}
}

func TestUNC_MimeFilterReadsFilesOnTheShare(t *testing.T) {
	unc := uncTree(t, "notes", "docs/")
	if err := os.WriteFile(filepath.Join(unc, "blob"), []byte{0xff, 0xfe, 0, 1}, 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := listDirectory(storage.NewFileURI(unc), listOptions{filter: storage.NewMimeTypeFileFilter([]string{"text/*"})})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range snap.entries {
		names = append(names, e.name)
	}
	if strings.Join(names, "|") != "docs|notes" && strings.Join(names, "|") != "notes|docs" || snap.filteredOut != 1 {
		t.Fatalf("a text filter keeps the text file and folders, got %v (%d filtered out)", names, snap.filteredOut)
	}
}

func TestUNC_UnreachableServerIsNotAMissingFolder(t *testing.T) {
	// Go counts ERROR_BAD_NETPATH as fs.ErrNotExist; an offline server must
	// neither drop its pinned folders from the sidebar nor be called a
	// missing folder.
	err := &fs.PathError{Op: "stat", Path: `\\nas\media`, Err: errorBadNetpath}
	if !errors.Is(err, fs.ErrNotExist) || !isServerUnreachable(err) {
		t.Fatal("ERROR_BAD_NETPATH is fs.ErrNotExist and an unreachable server")
	}
	if errors.Is(errServerUnreachable, fs.ErrNotExist) {
		t.Fatal("the probe's answer must not read as gone")
	}
	if msg := friendlyFSError(err); msg == "Folder not found" {
		t.Fatalf("message %q", msg)
	}
	if msg := friendlyFileError(err); msg == "No such file or folder" {
		t.Fatalf("message %q", msg)
	}
}
