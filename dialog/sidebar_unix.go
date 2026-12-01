//go:build !windows && !android && !ios && !wasm && !js

package dialog

import (
	"path/filepath"
	"sort"

	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
)

// computerRows is the file system root, which needs no checking.
func computerRows() []sidebarRow {
	return []sidebarRow{{kind: rowDevice, title: lang.L("Computer"), icon: theme.ComputerIcon(), uri: storage.NewFileURI("/"), available: true}}
}

// deviceCandidates are the root and the mounted external volumes.
func deviceCandidates() []placeCandidate {
	var out []placeCandidate
	for _, r := range computerRows() {
		out = append(out, placeCandidate{row: r})
	}
	return append(out, volumeCandidates(externalVolumePaths())...)
}

// volumeCandidates are the mounted volumes at paths, sorted and without
// duplicates, named after their mount point (the volume's label on most
// systems). Volumes that turn out to be gone are dropped.
func volumeCandidates(paths []string) []placeCandidate {
	clean := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, p := range paths {
		p = filepath.Clean(p)
		if p == "." || seen[p] {
			continue
		}
		seen[p] = true
		clean = append(clean, p)
	}
	sort.Strings(clean)

	out := make([]placeCandidate, 0, len(clean))
	for _, p := range clean {
		name := filepath.Base(p)
		if name == "." || name == string(filepath.Separator) {
			name = p
		}
		out = append(out, placeCandidate{
			row:      sidebarRow{kind: rowDevice, title: name, icon: theme.StorageIcon(), uri: storage.NewFileURI(p)},
			optional: true,
			probe:    probeFolder,
		})
	}
	return out
}
