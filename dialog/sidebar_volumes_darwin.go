//go:build darwin && !ios

package dialog

import (
	"os"
	"path/filepath"
)

// externalVolumePaths lists /Volumes. The start-up disk's entry is a link to
// "/", which the sidebar already shows as Computer, so links are skipped.
// Nothing here touches the volumes themselves (a network volume may hang);
// they are checked in the background.
func externalVolumePaths() []string {
	const volumesRoot = "/Volumes"
	entries, err := os.ReadDir(volumesRoot)
	if err != nil {
		return nil
	}

	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		paths = append(paths, filepath.Join(volumesRoot, entry.Name()))
	}
	return paths
}
