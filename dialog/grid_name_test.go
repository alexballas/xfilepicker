package dialog

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// runeWidth measures one unit per rune, so widths read as "runes per line".
func runeWidth(s string) float32 { return float32(utf8.RuneCountInString(s)) }

func TestFormatGridName_WordAwareWrapping(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dir   bool
		width float32
		want  string
	}{
		// Fits: one line, untouched.
		{"archive.zip", false, 12, "archive.zip"},
		{"README.md", false, 12, "README.md"},
		// Wraps after a space, never inside a word.
		{"Holiday Photos 2026", true, 14, "Holiday Photos\n2026"},
		{"budget 2026.xlsx", false, 12, "budget\n2026.xlsx"},
		// camelCase starts a new word.
		{"MyVacationPhotos.png", false, 12, "MyVacation\nPhotos.png"},
		// A separator beats the letter|digit boundary in "v2".
		{"report_final_v2.pdf", false, 14, "report_final_\nv2.pdf"},
		// The letter|digit boundary is used when nothing better fits.
		{"version12345", true, 8, "version\n12345"},
		// A short first word does not push the rest out of the cell: the
		// line is filled instead, so the whole name still shows.
		{"IMG_20240101_123456.jpg", false, 12, "IMG_20240101\n_123456.jpg"},
		// ...but an ordinary word is not cut mid-word; the name is shortened.
		{"Holiday Photograph.jpg", false, 12, "Holiday\nPh…graph.jpg"},
		// A single long token breaks between characters.
		{"abcdefghijklmnop", true, 8, "abcdefgh\nijklmnop"},
		{"abcdefghij.txt", false, 8, "abcdefgh\nij.txt"},
		// The extension stays whole, ".tar.gz" included.
		{"data.tar.gz", false, 8, "data\n.tar.gz"},
		{"backup_2026.tar.gz", false, 12, "backup_\n2026.tar.gz"},
		// A dotfile has no extension and its dot never stands alone.
		{".bashrc", false, 4, ".bas\nhrc"},
	} {
		var got string
		if tc.dir {
			got = formatGridNameWithMeasure(tc.name, "", tc.width, runeWidth)
		} else {
			got = formatGridNameWithMeasure(tc.name, displayExtension(tc.name), tc.width, runeWidth)
		}
		if got != tc.want {
			t.Errorf("%q at %v: got %q, want %q", tc.name, tc.width, got, tc.want)
		}
	}
}

func TestFormatGridName_MiddleEllipsisKeepsExtensionAndTail(t *testing.T) {
	name := "a_very_long_file_name_that_should_get_truncated_nicely_in_grid.tar.gz"
	got := formatGridNameWithMeasure(name, displayExtension(name), 14, runeWidth)
	lines := strings.Split(got, "\n")
	if len(lines) > gridNameLines {
		t.Fatalf("got %d lines, want at most %d: %q", len(lines), gridNameLines, got)
	}
	for _, l := range lines {
		if runeWidth(l) > 14 {
			t.Fatalf("line %q is wider than the cell", l)
		}
	}
	compact := strings.Join(lines, "")
	if strings.Count(compact, ellipsis) != 1 || strings.Contains(compact, "...") {
		t.Fatalf("expected exactly one %q marker, got %q", ellipsis, got)
	}
	// The tail is a whole word and the double extension survives.
	if !strings.HasSuffix(compact, "…grid.tar.gz") || !strings.HasPrefix(compact, "a_very_long") {
		t.Fatalf("expected start, tail and extension kept, got %q", got)
	}
	// Binary search finds the longest prefix: the cell is full.
	if n := utf8.RuneCountInString(compact); n < 26 {
		t.Fatalf("expected the two lines to be used fully, got %d runes: %q", n, got)
	}
}

func TestFormatGridName_ShortenedNamesStayReadable(t *testing.T) {
	for _, tc := range []struct {
		name     string
		dir      bool
		width    float32
		contains string
	}{
		{"alongtextheresomethingelse.png", false, 8, "…gelse.png"},
		{"averyverylongfoldername", true, 6, "…rname"},
		{"abcdefghijklmnopqrstuvwxyz.txt", false, 6, "ab…vwxyz.txt"},
	} {
		var got string
		if tc.dir {
			got = formatGridNameWithMeasure(tc.name, "", tc.width, runeWidth)
		} else {
			got = formatGridNameWithMeasure(tc.name, displayExtension(tc.name), tc.width, runeWidth)
		}
		lines := strings.Split(got, "\n")
		if len(lines) > gridNameLines {
			t.Errorf("%q: %d lines", tc.name, len(lines))
		}
		if compact := strings.Join(lines, ""); !strings.Contains(compact, tc.contains) {
			t.Errorf("%q at %v: got %q, want it to contain %q", tc.name, tc.width, got, tc.contains)
		}
	}
}

func TestNameTail_PrefersAWholeWord(t *testing.T) {
	for base, want := range map[string]string{
		"nicely_in_grid":             "grid",
		"alongtextheresomethingelse": "gelse",
		"holiday-photos":             "photos",
		"abc":                        "bc",
	} {
		if got := string(nameTail([]rune(base))); got != want {
			t.Errorf("nameTail(%q) = %q, want %q", base, got, want)
		}
	}
}
