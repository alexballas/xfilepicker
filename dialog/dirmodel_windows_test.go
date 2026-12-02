package dialog

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Go 1.23+ lstat reports a directory junction as irregular, not as a
// symlink; unfollowed it was listed as an empty file that the type filter
// hid and Open handed over as a file.
func TestListDirectory_FollowsJunctions(t *testing.T) {
	root := makeTree(t, "target/clip.mp4")
	link := filepath.Join(root, "link")
	broken := filepath.Join(root, "broken")
	gone := filepath.Join(root, "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, j := range [][2]string{{link, filepath.Join(root, "target")}, {broken, gone}} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", j[0], j[1]).CombinedOutput(); err != nil {
			t.Skipf("mklink /J: %v %s", err, out)
		}
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	snap, err := listDirectory(listerFor(t, root), listOptions{})
	if err != nil {
		t.Fatal(err)
	}
	names := entriesByName(snap.entries)
	tt := []struct {
		name               string
		isDir, isLink, bad bool
	}{
		{"link", true, true, false},
		{"broken", false, true, true},
	}
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			e := names[tc.name]
			if e == nil {
				t.Fatalf("%s not listed", tc.name)
			}
			if e.isDir != tc.isDir || e.isLink != tc.isLink || e.brokenLink != tc.bad {
				t.Fatalf("dir %v link %v broken %v, want %v %v %v", e.isDir, e.isLink, e.brokenLink, tc.isDir, tc.isLink, tc.bad)
			}
		})
	}
}
