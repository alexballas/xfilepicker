package dialog

import (
	"strings"
	"testing"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/theme"
)

func TestFormatSize(t *testing.T) {
	for n, want := range map[int64]string{
		0:                 "0 bytes",
		1:                 "1 byte",
		842:               "842 bytes",
		999:               "999 bytes",
		1000:              "1.0 KB",
		14_200:            "14.2 KB",
		99_940:            "99.9 KB",
		99_960:            "100 KB",
		142_000:           "142 KB",
		999_999:           "1.0 MB",
		1_300_000:         "1.3 MB",
		2_100_000_000:     "2.1 GB",
		5_000_000_000_000: "5.0 TB",
		-1:                "—",
	} {
		if got := formatSize(n); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestFormatModified(t *testing.T) {
	loc := time.FixedZone("test", 2*60*60)
	now := time.Date(2026, time.March, 12, 15, 30, 0, 0, loc) // a Thursday
	for _, tc := range []struct {
		t    time.Time
		want string
	}{
		{time.Date(2026, time.March, 12, 14, 5, 0, 0, loc), "Today 14:05"},
		{time.Date(2026, time.March, 12, 0, 0, 0, 0, loc), "Today 00:00"},
		{time.Date(2026, time.March, 11, 9, 12, 0, 0, loc), "Yesterday 09:12"},
		{time.Date(2026, time.March, 11, 23, 59, 0, 0, loc), "Yesterday 23:59"},
		{time.Date(2026, time.March, 9, 18, 40, 0, 0, loc), "Monday 18:40"},
		{time.Date(2026, time.March, 6, 8, 0, 0, 0, loc), "Friday 08:00"}, // 6 days ago
		{time.Date(2026, time.March, 5, 8, 0, 0, 0, loc), "Mar 5"},        // a week ago
		{time.Date(2026, time.January, 1, 8, 0, 0, 0, loc), "Jan 1"},
		{time.Date(2025, time.March, 1, 8, 0, 0, 0, loc), "Mar 1, 2025"},
		{time.Date(2026, time.December, 24, 8, 0, 0, 0, loc), "Dec 24"}, // future, this year
		{time.Date(2027, time.January, 2, 8, 0, 0, 0, loc), "Jan 2, 2027"},
		// Converted to now's zone: 23:30 UTC on the 11th is 01:30 on the 12th.
		{time.Date(2026, time.March, 11, 23, 30, 0, 0, time.UTC), "Today 01:30"},
		{time.Time{}, "—"},
	} {
		if got := formatModified(tc.t, now); got != tc.want {
			t.Errorf("formatModified(%v) = %q, want %q", tc.t, got, tc.want)
		}
	}
}

func TestKindFor(t *testing.T) {
	test.NewTempApp(t)
	entry := func(name string, dir bool) *fileEntry {
		return newBareEntry(storage.NewFileURI("/tmp/"+name), dir)
	}
	for _, tc := range []struct {
		e    *fileEntry
		want string
	}{
		{entry("Photos.png", true), "Folder"},
		{entry("a.png", false), "PNG Image"},
		{entry("b.JPEG", false), "JPEG Image"},
		{entry("song.mp3", false), "Audio"},
		{entry("clip.mkv", false), "Video"},
		{entry("q3.pdf", false), "PDF Document"},
		{entry("notes.txt", false), "Plain Text"},
		{entry("README.md", false), "Markdown"},
		{entry("main.go", false), "Source Code"},
		{entry("backup.tar.gz", false), "Archive"},
		{entry("archive.zip", false), "Archive"},
		{entry("budget.xlsx", false), "Spreadsheet"},
		{entry("letter.odt", false), "Document"},
		{entry("deck.pptx", false), "Presentation"},
		{entry("data.json", false), "JSON File"},
		{entry("Makefile", false), "File"},
		{entry(".bashrc", false), "File"},
	} {
		if got := kindFor(tc.e); got != tc.want {
			t.Errorf("kindFor(%q) = %q, want %q", tc.e.name, got, tc.want)
		}
	}
}

func TestMetaColumns_FolderAndUnknownValues(t *testing.T) {
	test.NewTempApp(t)
	dir := newBareEntry(storage.NewFileURI("/tmp/Projects"), true)
	dir.hasInfo = true
	if got := sizeFor(dir); got != "—" {
		t.Errorf("folder size = %q, want —", got)
	}
	bare := newBareEntry(storage.NewFileURI("/tmp/x.txt"), false)
	if got, want := sizeFor(bare)+modifiedFor(bare, time.Now()), "——"; got != want {
		t.Errorf("unknown metadata = %q, want %q", got, want)
	}
}

func TestListColumns_DropKindThenSizeThenModified(t *testing.T) {
	test.NewTempApp(t)
	m := listMetrics()
	// The narrowest width at which each set of columns fits.
	withMod := m.nameMin + m.gap + m.mod + m.margin
	withSize := withMod + m.gap + m.size
	withKind := withSize + m.gap + m.kind

	for _, tc := range []struct {
		width                      float32
		showMod, showSize, showKnd bool
	}{
		{withMod - 1, false, false, false},
		{withMod, true, false, false},
		{withSize - 1, true, false, false},
		{withSize, true, true, false},
		{withKind - 1, true, true, false},
		{withKind, true, true, true},
		{1200, true, true, true},
	} {
		c := listColumns(tc.width)
		if c.showMod != tc.showMod || c.showSize != tc.showSize || c.showKind != tc.showKnd {
			t.Errorf("width %v: columns mod=%v size=%v kind=%v, want %v %v %v",
				tc.width, c.showMod, c.showSize, c.showKind, tc.showMod, tc.showSize, tc.showKnd)
		}
		if c.nameW < m.nameMin && (c.showMod || c.showSize || c.showKind) {
			t.Errorf("width %v: name column %v narrower than its minimum %v", tc.width, c.nameW, m.nameMin)
		}
	}

	// Columns are ordered Name | Modified | Size | Kind with a gap between
	// each, and the last one ends a margin before the row's edge.
	c := listColumns(1000)
	if c.modX != c.nameW+m.gap || c.sizeX != c.modX+c.modW+m.gap || c.kindX != c.sizeX+c.sizeW+m.gap {
		t.Fatalf("columns out of order: %+v", c)
	}
	if end := c.kindX + c.kindW; end != 1000-m.margin {
		t.Fatalf("last column ends at %v, want %v", end, 1000-m.margin)
	}
	// Typical values fit their columns.
	if w := measureBody("Wednesday 18:40"); w > c.modW {
		t.Errorf("Modified column %v too narrow for a weekday date (%v)", c.modW, w)
	}
	if w := measureBody("999.9 MB"); w > c.sizeW {
		t.Errorf("Size column %v too narrow (%v)", c.sizeW, w)
	}
}

func measureBody(s string) float32 {
	return fyne.MeasureText(s, theme.TextSize(), fyne.TextStyle{}).Width
}

// A name cut at a space does not leave a gap before the ellipsis.
func TestEllipsize_NoSpaceBeforeEllipsis(t *testing.T) {
	test.NewTempApp(t)
	size := theme.TextSize()
	full := fyne.MeasureText("Shared Drive", size, fyne.TextStyle{}).Width
	for w := float32(10); w < full; w++ {
		got := ellipsize("Shared Drive", w, size)
		if strings.HasSuffix(got, " "+ellipsis) {
			t.Fatalf("width %v: %q has a space before the ellipsis", w, got)
		}
	}
}
