package dialog

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
)

func TestParseRecords(t *testing.T) {
	got := parseRecords("/a/Projects\x1fProjects\x1e/b/media\x1f\x1e\x1fnameless\x1e")
	if len(got) != 2 || got[0] != (bookmark{"/a/Projects", "Projects"}) || got[1] != (bookmark{"/b/media", ""}) {
		t.Fatalf("records without a path are skipped, got %v", got)
	}
}

func TestBookmarkCandidates_NameFallsBackToTheFolder(t *testing.T) {
	root := makeTree(t, "media/")
	cands := bookmarkCandidates([]bookmark{{path: filepath.Join(root, "media")}}, map[string]bool{})
	if len(cands) != 1 || cands[0].row.title != "media" {
		t.Fatalf("a bookmark without a name is shown by its folder's, got %v", cands)
	}
}

// packageDialog opens a dialog on a folder holding Photos.photoslibrary,
// marked as a package the way the macOS listing does.
func packageDialog(t *testing.T, mode openDialogMode) (*fileDialog, *fileEntry) {
	t.Helper()
	d, root := openTreeDialog(t, mode, "Photos.photoslibrary/database/", "a.txt")
	e := d.fileList.entry(storage.NewFileURI(filepath.Join(root, "Photos.photoslibrary")))
	e.isDir, e.isPackage = false, true
	e.ext = kindExtension(e.name, false)
	return d, e
}

func TestPackage_ListsAndNamesLikeAFile(t *testing.T) {
	_, e := packageDialog(t, openDialogModeFile)
	if kindFor(e) != "Package" || sizeFor(e) != noValue {
		t.Fatalf("a package reads as one item without a size, got %q %q", kindFor(e), sizeFor(e))
	}
	app := &fileEntry{name: "Safari.app", isPackage: true, ext: kindExtension("Safari.app", false)}
	if kindFor(app) != "Application" {
		t.Fatalf("an .app is an Application, got %q", kindFor(app))
	}
}

func TestPackage_MenuShowsItsContents(t *testing.T) {
	d, e := packageDialog(t, openDialogModeFile)
	var show func()
	for _, it := range d.itemMenu(e).Items {
		if it.Label == "Show Package Contents" {
			show = it.Action
		}
	}
	if show == nil {
		t.Fatal("a package's menu offers Show Package Contents")
	}
	show()
	if !strings.HasSuffix(nativePath(d.dir), "Photos.photoslibrary") || indexOfName(d, "database") < 0 {
		t.Fatalf("Show Package Contents opens the package, at %s", nativePath(d.dir))
	}
}

func TestPackage_OpenExplainsInsteadOfFailing(t *testing.T) {
	d, e := packageDialog(t, openDialogModeFile)
	called := false
	d.callback = func(rs []fyne.URIReadCloser, err error) { closeReaders(rs, err); called = true }
	d.Select(d.fileList.indexOf(e.key))
	d.confirm()
	if called || !d.shown || !d.bannerBox.Visible() || !strings.Contains(d.banner.message.Text, "is a package") {
		t.Fatalf("opening a package keeps the dialog and explains, called=%v banner %q", called, d.banner.message.Text)
	}
}

func TestPackage_MultipleOpenLeavesItOutLikeAFolder(t *testing.T) {
	d, _ := packageDialog(t, openDialogModeFile)
	d.allowMultiple = true
	var got []string
	d.callback = func(rs []fyne.URIReadCloser, err error) {
		for _, r := range rs {
			got = append(got, r.URI().Name())
		}
		closeReaders(rs, err)
	}
	d.SelectAll()
	if s := d.footerState(); !s.enabled || s.confirm != "Open" || !strings.Contains(s.secondary, "1 package ignored") {
		t.Fatalf("the footer counts the package out: %q %q enabled=%v", s.confirm, s.secondary, s.enabled)
	}
	d.confirm()
	if strings.Join(got, ",") != "a.txt" || d.shown {
		t.Fatalf("Open hands over the files and leaves the package out, got %v (shown=%v)", got, d.shown)
	}
}

func TestPackage_SaveRefusesItsName(t *testing.T) {
	d, root, saved := saveDialog(t, "report.txt", "Tool.app/Contents/", "old.txt")
	e := d.fileList.entry(storage.NewFileURI(filepath.Join(root, "Tool.app")))
	e.isDir, e.isPackage = false, true
	before := nativePath(d.dir)
	for _, name := range []string{"Tool.app", "tool.APP"} {
		if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && name != "Tool.app" {
			continue // names match case-insensitively only there
		}
		d.saveName.SetText(name)
		if s := d.footerState(); s.enabled || !strings.Contains(s.hint, "is a package") {
			t.Fatalf("%s: Save must refuse a package, got hint %q enabled=%v", name, s.hint, s.enabled)
		}
		d.confirm()
		if len(*saved) != 0 || nativePath(d.dir) != before {
			t.Fatalf("%s: Save neither writes nor enters the package (saved %v, at %s)", name, *saved, nativePath(d.dir))
		}
	}
}

func TestPlatformFiles_DeclareEachHookOnce(t *testing.T) {
	// CI builds only Linux, Windows and macOS; iOS also matches the darwin
	// build tag, so a platform file can clash there unnoticed. Each platform
	// hook must come from exactly one file on every target.
	hooks := []string{"nativeBookmarks", "userDirs", "isPackageDir"}
	for _, target := range [][2]string{
		{"linux", "amd64"}, {"freebsd", "amd64"}, {"windows", "amd64"}, {"darwin", "arm64"},
		{"ios", "arm64"}, {"android", "arm64"}, {"js", "wasm"},
	} {
		for _, cgo := range []bool{false, true} {
			if target[0] == "darwin" && !cgo {
				continue // refyne itself needs cgo on macOS
			}
			ctx := build.Default
			ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = target[0], target[1], cgo
			pkg, err := ctx.ImportDir(".", 0)
			if err != nil {
				t.Fatalf("%s cgo=%v: %v", target[0], cgo, err)
			}
			declared := map[string][]string{}
			fset := token.NewFileSet()
			for _, name := range slices.Concat(pkg.GoFiles, pkg.CgoFiles) {
				f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
				if err != nil {
					t.Fatal(err)
				}
				for _, d := range f.Decls {
					if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name != "init" {
						declared[fn.Name.Name] = append(declared[fn.Name.Name], name)
					}
				}
			}
			for fn, files := range declared {
				if len(files) > 1 {
					t.Errorf("%s cgo=%v: %s declared in %v", target[0], cgo, fn, files)
				}
			}
			for _, fn := range hooks {
				if len(declared[fn]) != 1 {
					t.Errorf("%s cgo=%v: %s declared in %v", target[0], cgo, fn, declared[fn])
				}
			}
		}
	}
}
