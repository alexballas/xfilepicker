//go:build !darwin || ios

package dialog

// isPackageDir is false outside macOS: only Finder treats folders such as
// apps as single items.
func isPackageDir(_, _ string) bool { return false }
