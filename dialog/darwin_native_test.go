//go:build darwin && !ios

package dialog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexballas/refyne/v2/storage"
)

func TestIsPackageDir_AsksLaunchServices(t *testing.T) {
	root := makeTree(t, "Tool.app/Contents/", "Photos.photoslibrary/", "plain/", "dotted.folder/")
	for name, want := range map[string]bool{"Tool.app": true, "Photos.photoslibrary": true, "plain": false, "dotted.folder": false} {
		if got := isPackageDir(filepath.Join(root, name)); got != want {
			t.Errorf("%s: package %v, want %v", name, got, want)
		}
	}
}

func TestListing_TreatsPackagesAsItems(t *testing.T) {
	root := makeTree(t, "Tool.app/Contents/", "plain/")
	entries, err := readFileDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		want := e.name == "Tool.app"
		if e.isPackage != want || e.isDir == want {
			t.Errorf("%s: package %v dir %v", e.name, e.isPackage, e.isDir)
		}
	}
	snap, err := listDirectory(storage.NewFileURI(root), listOptions{foldersOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range snap.entries {
		if want := e.name == "Tool.app"; e.inert != want {
			t.Errorf("folder mode: %s inert %v, want %v (a package is not a folder to choose)", e.name, e.inert, want)
		}
	}
}

func TestListing_LinkedPackageIsAnItem(t *testing.T) {
	root := makeTree(t, "real/Tool.app/Contents/")
	if err := os.Symlink(filepath.Join(root, "real", "Tool.app"), filepath.Join(root, "Tool.app")); err != nil {
		t.Fatal(err)
	}
	entries, err := readFileDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.name == "Tool.app" && (!e.isPackage || e.isDir) {
			t.Fatal("a link to a package is listed as one item, as Finder does (Safari.app)")
		}
	}
}

func TestNativeBookmarks_ReadsFinderFavorites(t *testing.T) {
	// The favourites depend on the machine; every one must be a real path.
	for _, b := range nativeBookmarks("") {
		if _, err := os.Stat(b.path); err != nil || b.label == "" {
			t.Errorf("favourite %+v: %v", b, err)
		}
	}
}

func TestNativeBookmarks_LeaveOutPackages(t *testing.T) {
	root := makeTree(t, "Tool.app/Contents/", "plain/")
	got := withoutPackages([]bookmark{
		{path: filepath.Join(root, "Tool.app"), label: "Tool"},
		{path: filepath.Join(root, "plain"), label: "plain"},
	})
	if len(got) != 1 || got[0].label != "plain" {
		t.Fatalf("an app in Finder's favorites is not a folder bookmark, got %+v", got)
	}
}

func TestListing_LinkWithoutExtensionToAPackageIsAnItem(t *testing.T) {
	root := makeTree(t, "real/Tool.app/Contents/")
	if err := os.Symlink(filepath.Join(root, "real", "Tool.app"), filepath.Join(root, "Tool")); err != nil {
		t.Fatal(err)
	}
	entries, err := readFileDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.name == "Tool" && (!e.isPackage || e.isDir) {
			t.Fatal("a link is judged by its target: Tool -> Tool.app is the package")
		}
	}
}

func TestSave_PackageByNameOrPathIsRefused(t *testing.T) {
	d, _, saved := saveDialog(t, "report.txt", "Tool.app/Contents/", "sub/Tool.app/Contents/")
	for _, name := range []string{"Tool.app", "sub/Tool.app"} {
		d.saveName.SetText(name)
		if s := d.footerState(); s.enabled || !strings.Contains(s.hint, "is a package") {
			t.Fatalf("%s: Save must refuse a package, got hint %q enabled=%v", name, s.hint, s.enabled)
		}
		d.confirm()
		if len(*saved) != 0 || strings.Contains(nativePath(d.dir), "Tool.app") {
			t.Fatalf("%s: Save neither writes nor enters the package (saved %v, at %s)", name, *saved, nativePath(d.dir))
		}
	}
}
