package dialog

import (
	"fmt"
	"strings"
	"time"

	"github.com/alexballas/refyne/v2/lang"
)

// noValue stands in for metadata that is unknown or meaningless, such as the
// size of a folder.
const noValue = "—"

// formatSize renders a byte count with decimal units, as GNOME and macOS do:
// "0 bytes", "842 bytes", "14.2 KB", "142 KB", "1.3 MB". Values below 100 keep
// one decimal; larger ones are whole numbers.
func formatSize(n int64) string {
	if n < 0 {
		return noValue
	}
	if n < 1000 {
		unit := lang.L("bytes")
		if n == 1 {
			unit = lang.L("byte")
		}
		return fmt.Sprintf("%d %s", n, unit)
	}

	units := []string{"KB", "MB", "GB", "TB", "PB"}
	v := float64(n) / 1000
	i := 0
	// Move up a unit when rounding would print 1000 or more ("1000 KB").
	for i < len(units)-1 && roundForSize(v) >= 1000 {
		v /= 1000
		i++
	}
	if roundForSize(v) < 100 {
		return fmt.Sprintf("%.1f %s", v, lang.L(units[i]))
	}
	return fmt.Sprintf("%.0f %s", v, lang.L(units[i]))
}

// roundForSize rounds v the way formatSize prints it.
func roundForSize(v float64) float64 {
	if v < 99.95 {
		return float64(int64(v*10+0.5)) / 10
	}
	return float64(int64(v + 0.5))
}

// formatModified renders a modification time relative to now: "Today 14:05",
// "Yesterday 09:12", the weekday within the last week ("Monday 18:40"),
// "Mar 1" earlier this year and "Mar 1, 2025" before that. A zero time is
// unknown.
func formatModified(t, now time.Time) string {
	if t.IsZero() {
		return noValue
	}
	t = t.In(now.Location())
	clock := t.Format("15:04")

	day := func(x time.Time) time.Time {
		y, m, d := x.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, x.Location())
	}
	// Whole calendar days between the two dates; AddDate keeps DST changes
	// from turning a day into 23 or 25 hours.
	today, then := day(now), day(t)
	switch {
	case then.Equal(today):
		return fmt.Sprintf(lang.L("Today %s"), clock)
	case then.Equal(today.AddDate(0, 0, -1)):
		return fmt.Sprintf(lang.L("Yesterday %s"), clock)
	case then.Before(today) && !then.Before(today.AddDate(0, 0, -6)):
		return t.Format("Monday 15:04")
	case t.Year() == now.Year():
		return t.Format("Jan 2")
	default:
		return t.Format("Jan 2, 2006")
	}
}

// kindNames maps a lowercased extension (without the dot) to its kind label.
// Images are handled separately so they can name their format.
var kindNames = func() map[string]string {
	groups := map[string][]string{
		"Audio":        {"mp3", "flac", "ogg", "oga", "opus", "wav", "m4a", "aac", "wma", "aiff"},
		"Video":        {"mp4", "m4v", "mkv", "webm", "mov", "avi", "wmv", "flv", "mpg", "mpeg"},
		"PDF Document": {"pdf"},
		"Plain Text":   {"txt", "log"},
		"Markdown":     {"md", "markdown"},
		"Source Code": {"go", "py", "js", "jsx", "ts", "tsx", "rs", "c", "h", "cpp", "hpp", "cc",
			"java", "kt", "swift", "cs", "rb", "php", "lua", "sh"},
		"Archive":      {"zip", "tar", "gz", "tgz", "xz", "bz2", "zst", "7z", "rar", "tar.gz", "tar.bz2", "tar.xz", "tar.zst"},
		"Spreadsheet":  {"xlsx", "xls", "ods", "csv"},
		"Document":     {"docx", "doc", "odt", "rtf"},
		"Presentation": {"pptx", "ppt", "odp", "key"},
	}
	m := make(map[string]string)
	for kind, exts := range groups {
		for _, ext := range exts {
			m[ext] = kind
		}
	}
	return m
}()

var imageExtensions = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true, "webp": true, "svg": true,
	"bmp": true, "tif": true, "tiff": true, "heic": true, "avif": true, "ico": true,
}

// kindFor describes what an entry is: "Folder", a curated kind for common
// extensions ("PNG Image", "Archive", "Source Code"), otherwise "<EXT> File",
// or a plain "File" when the name has no extension (Makefile, .bashrc,
// binaries): calling those "Document" would sort them with Word files.
func kindFor(e *fileEntry) string {
	if e.isDir {
		return lang.L("Folder")
	}
	ext := strings.TrimPrefix(e.ext, ".")
	if e.isPackage {
		if ext == "app" {
			return lang.L("Application")
		}
		if kind, ok := kindNames[ext]; ok {
			return lang.L(kind)
		}
		return lang.L("Package")
	}
	if ext == "" {
		return lang.L("File")
	}
	if imageExtensions[ext] {
		return fmt.Sprintf(lang.L("%s Image"), strings.ToUpper(ext))
	}
	if kind, ok := kindNames[ext]; ok {
		return lang.L(kind)
	}
	return fmt.Sprintf(lang.L("%s File"), strings.ToUpper(ext))
}

// sizeFor is the Size column text: folders and entries without metadata show
// no value.
func sizeFor(e *fileEntry) string {
	if e.isDir || e.isPackage || !e.hasInfo {
		return noValue
	}
	return formatSize(e.size)
}

// modifiedFor is the Modified column text.
func modifiedFor(e *fileEntry, now time.Time) string {
	if !e.hasInfo {
		return noValue
	}
	return formatModified(e.modTime, now)
}
