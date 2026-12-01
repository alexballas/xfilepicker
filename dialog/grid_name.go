package dialog

import (
	"strings"
	"unicode"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/theme"
)

// ellipsis marks the text left out of a name that does not fit.
const ellipsis = "…"

// formatGridName lays out an item name for a grid cell width wide, measuring
// with the current theme's text size. See formatGridNameWithMeasure.
func formatGridName(name string, isDir bool, width float32, style fyne.TextStyle) string {
	if name == "" || width <= 0 {
		return name
	}
	// The label insets its text by the inner padding on both sides; keep a
	// little extra so rounding never clips the last glyph.
	width = max32(width-theme.InnerPadding()*2-2, 0)

	textSize := theme.TextSize()
	measure := func(s string) float32 {
		return fyne.MeasureText(s, textSize, style).Width
	}
	if isDir {
		return formatGridFolderNameWithMeasure(name, width, measure)
	}
	return formatGridFileNameWithMeasure(name, width, measure)
}

// formatGridFileNameWithMeasure wraps a file name onto at most gridNameLines
// lines at word-like boundaries, keeping its extension whole. A name that does
// not fit is shortened in the middle, keeping the start, a short tail and the
// extension ("a_very_long_fi…grid.tar.gz").
func formatGridFileNameWithMeasure(name string, width float32, measure func(string) float32) string {
	return formatGridNameWithMeasure(name, displayExtension(name), width, measure)
}

// formatGridFolderNameWithMeasure is formatGridFileNameWithMeasure for folder
// names, which have no extension.
func formatGridFolderNameWithMeasure(name string, width float32, measure func(string) float32) string {
	return formatGridNameWithMeasure(name, "", width, measure)
}

func formatGridNameWithMeasure(name, ext string, width float32, measure func(string) float32) string {
	if name == "" || width <= 0 {
		return name
	}
	if lines, ok := wrapName(name, len([]rune(ext)), width, gridNameLines, measure); ok {
		return strings.Join(lines, "\n")
	}

	glue := len([]rune(ext))
	base := []rune(strings.TrimSuffix(name, ext))
	tail := nameTail(base)
	prefix := base[:len(base)-len(tail)]
	suffix := ellipsis + string(tail) + ext

	fits := func(p int) ([]string, bool) {
		return wrapName(string(prefix[:p])+suffix, glue, width, gridNameLines, measure)
	}
	// Fitting is monotonic in the prefix length, so binary search for the
	// longest prefix that still fits.
	lo, hi := 0, len(prefix)
	if _, ok := fits(0); ok {
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if _, ok := fits(mid); ok {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		lines, _ := fits(lo)
		return strings.Join(lines, "\n")
	}

	// Far narrower than any real cell: show as much of the end as fits.
	return wrapTextToLines(suffix, width, gridNameLines, measure)
}

// displayExtension returns the extension of a file name as written, matching
// the kind extension (so "x.tar.gz" keeps ".tar.gz"). Dotfiles without a
// further extension have none.
func displayExtension(name string) string {
	ext := kindExtension(name, false)
	if ext == "" {
		return ""
	}
	return name[len(name)-len(ext):]
}

// nameTail picks the 4 to 6 runes kept from the end of a shortened name,
// preferring a whole word ("grid" from "nicely_in_grid") and otherwise 5.
func nameTail(base []rune) []rune {
	if len(base) <= 6 {
		return base[len(base)/2:]
	}
	for n := 4; n <= 6; n++ {
		if breakAt(base, len(base)-n) == strongBreak {
			return base[len(base)-n:]
		}
	}
	return base[len(base)-5:]
}

type breakKind int

const (
	noBreak breakKind = iota
	// weakBreak is between a letter and a digit ("v" | "2"); it is only used
	// when no strong break fits on the line.
	weakBreak
	// strongBreak follows a separator or starts a camelCase word.
	strongBreak
)

// breakAt classifies the boundary before runes[i] as a place to wrap.
func breakAt(runes []rune, i int) breakKind {
	if i <= 0 || i >= len(runes) {
		return noBreak
	}
	prev, cur := runes[i-1], runes[i]
	switch {
	case prev == ' ' || prev == '_' || prev == '-' || prev == '.':
		return strongBreak
	case unicode.IsLower(prev) && unicode.IsUpper(cur):
		return strongBreak
	case unicode.IsLetter(prev) && unicode.IsDigit(cur), unicode.IsDigit(prev) && unicode.IsLetter(cur):
		return weakBreak
	}
	return noBreak
}

// wrapName wraps text into at most maxLines lines no wider than width and
// reports whether all of it fit. The final glue runes (an extension) are kept
// whole: rather than cutting into them, a line ends just before them. Spaces
// at a wrap are dropped.
func wrapName(text string, glue int, width float32, maxLines int, measure func(string) float32) ([]string, bool) {
	runes := []rune(text)
	if len(runes) == 0 || width <= 0 || maxLines <= 0 {
		return []string{text}, false
	}
	return wrapRunes(runes, 0, len(runes)-glue, width, maxLines, measure)
}

// wrapRunes wraps runes[start:] for wrapName; limit is where the glued
// extension starts. A line ends at the last strong break that fits, else the
// last weak break, else wherever the width runs out. When the rest then does
// not fit the lines left, the weak break is tried next, and filling the line
// is tried when the word break would leave it less than half full, so a short
// first word ("IMG_") cannot push the rest of a name out of the cell. A
// longer line is not cut mid-word; the caller shortens the name instead.
func wrapRunes(runes []rune, start, limit int, width float32, maxLines int, measure func(string) float32) ([]string, bool) {
	n := len(runes)
	end := start + len([]rune(fitPrefixByWidth(string(runes[start:]), width, measure)))
	if end == start {
		return nil, false // not even one rune fits
	}
	// A space that did not fit can still end the line: it is dropped.
	if end < n && runes[end] == ' ' {
		end++
	}
	if end == n {
		return []string{strings.TrimRight(string(runes[start:]), " ")}, true
	}
	forced := end
	if end > limit && limit > start {
		forced = limit // a forced break would split the extension
	}
	strong, weak := lastBreaks(runes, start, end, limit)
	if preferred := max(strong, weak); preferred > start && preferred-start >= (end-start)/2 {
		forced = -1
	}

	var first []string
	tried := start
	for _, b := range []int{strong, weak, forced} {
		if b <= start || b == tried {
			continue
		}
		tried = b
		lines := []string{strings.TrimRight(string(runes[start:b]), " ")}
		next := b
		for next < n && runes[next] == ' ' {
			next++
		}
		if next >= n {
			return lines, true
		}
		if maxLines == 1 {
			return lines, false
		}
		rest, ok := wrapRunes(runes, next, limit, width, maxLines-1, measure)
		lines = append(lines, rest...)
		if ok {
			return lines, true
		}
		if first == nil {
			first = lines
		}
	}
	return first, false
}

// lastBreaks returns the last strong and the last weak wrap positions in
// (start, end], or -1 for none. Positions inside the glued extension (after
// limit) are not considered, and neither is a break that would leave a single
// rune (such as a dotfile's leading dot) on its own.
func lastBreaks(runes []rune, start, end, limit int) (strong, weak int) {
	strong, weak = -1, -1
	for i := min(end, limit); i > start+1 && strong < 0; i-- {
		switch breakAt(runes, i) {
		case strongBreak:
			strong = i
		case weakBreak:
			if weak < 0 {
				weak = i
			}
		}
	}
	return strong, weak
}

// wrapTextToLines wraps text across multiple lines, each fitting within width.
// The last line is truncated from the start (suffix-fit) if needed to ensure visibility.
func wrapTextToLines(text string, width float32, maxLines int, measure func(string) float32) string {
	if text == "" || width <= 0 || maxLines <= 0 {
		return text
	}
	if measure(text) <= width {
		return text
	}

	lines := make([]string, 0, maxLines)
	remaining := text

	for len(lines) < maxLines && remaining != "" {
		if len(lines) == maxLines-1 {
			// Last line: fit suffix to ensure end is visible.
			line := fitSuffixByWidth(remaining, width, measure)
			if line != "" {
				lines = append(lines, line)
			}
			break
		}
		head := fitPrefixByWidth(remaining, width, measure)
		if head == "" {
			// Can't fit anything, just take the suffix on last line.
			lines = append(lines, fitSuffixByWidth(remaining, width, measure))
			break
		}
		lines = append(lines, head)
		remaining = strings.TrimPrefix(remaining, head)
	}

	return strings.Join(lines, "\n")
}

// fitPrefixByWidth returns the longest prefix of s no wider than width.
func fitPrefixByWidth(s string, width float32, measure func(string) float32) string {
	if s == "" || width <= 0 {
		return ""
	}
	if measure(s) <= width {
		return s
	}

	runes := []rune(s)
	low, high := 1, len(runes)
	best := 0
	for low <= high {
		mid := (low + high) / 2
		if measure(string(runes[:mid])) <= width {
			best = mid
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	return string(runes[:best])
}

// fitSuffixByWidth returns the longest suffix of s no wider than width.
func fitSuffixByWidth(s string, width float32, measure func(string) float32) string {
	if s == "" || width <= 0 {
		return ""
	}
	if measure(s) <= width {
		return s
	}

	runes := []rune(s)
	low, high := 0, len(runes)
	bestStart := len(runes)
	for low <= high {
		mid := (low + high) / 2
		if mid >= len(runes) {
			break
		}
		if measure(string(runes[mid:])) <= width {
			bestStart = mid
			high = mid - 1
		} else {
			low = mid + 1
		}
	}
	return string(runes[bestStart:])
}

func stableGridLabelWidth(baseWidth, actualWidth float32) float32 {
	if baseWidth <= 0 {
		return actualWidth
	}
	// Keep truncation stable at the minimum stretched width. If a cell is ever
	// narrower than base (very tight layouts), fall back to actual width.
	if actualWidth > 0 && actualWidth < baseWidth {
		return actualWidth
	}
	return baseWidth
}
