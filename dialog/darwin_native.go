//go:build darwin && !ios && cgo

package dialog

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework CoreServices -framework CoreFoundation
#include <CoreServices/CoreServices.h>
#include <stdlib.h>
#include <string.h>

// xfpAppend appends s and the separator sep to the malloc'd buffer *buf.
static void xfpAppend(char **buf, size_t *len, size_t *cap, const char *s, char sep) {
	size_t n = strlen(s);
	if (*len + n + 2 > *cap) {
		*cap = (*len + n + 2) * 2;
		*buf = realloc(*buf, *cap);
	}
	memcpy(*buf + *len, s, n);
	*len += n;
	(*buf)[(*len)++] = sep;
	(*buf)[*len] = 0;
}

// xfpFavorites lists the Finder sidebar favorites that are folders on disk
// as "path\x1fname\x1e" records. AirDrop, Recents and other items without a
// file URL are skipped; nothing is mounted or asked of the user. The caller
// frees the result.
static char *xfpFavorites(void) {
	LSSharedFileListRef list = LSSharedFileListCreate(NULL, kLSSharedFileListFavoriteItems, NULL);
	if (!list) return NULL;
	UInt32 seed;
	CFArrayRef items = LSSharedFileListCopySnapshot(list, &seed);
	char *buf = NULL; size_t len = 0, cap = 0;
	for (CFIndex i = 0; items && i < CFArrayGetCount(items); i++) {
		LSSharedFileListItemRef item = (LSSharedFileListItemRef)CFArrayGetValueAtIndex(items, i);
		CFURLRef url = LSSharedFileListItemCopyResolvedURL(item,
			kLSSharedFileListNoUserInteraction | kLSSharedFileListDoNotMountVolumes, NULL);
		if (!url) continue;
		char path[PATH_MAX], name[1024] = "";
		Boolean ok = CFURLGetFileSystemRepresentation(url, true, (UInt8 *)path, sizeof path);
		CFRelease(url);
		if (!ok) continue;
		CFStringRef label = LSSharedFileListItemCopyDisplayName(item);
		if (label) {
			CFStringGetCString(label, name, sizeof name, kCFStringEncodingUTF8);
			CFRelease(label);
		}
		xfpAppend(&buf, &len, &cap, path, 0x1f);
		xfpAppend(&buf, &len, &cap, name, 0x1e);
	}
	if (items) CFRelease(items);
	CFRelease(list);
	return buf;
}

// xfpIsPackage reports whether the folder at path is a package (an app, a
// Photos library, ...), which Finder shows and opens as a single item.
static int xfpIsPackage(const char *path) {
	CFURLRef url = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)path, strlen(path), true);
	if (!url) return 0;
	CFBooleanRef value = NULL;
	int pkg = 0;
	if (CFURLCopyResourcePropertyForKey(url, kCFURLIsPackageKey, &value, NULL) && value) {
		pkg = CFBooleanGetValue(value);
		CFRelease(value);
	}
	CFRelease(url);
	return pkg;
}
*/
import "C"

import (
	"path/filepath"
	"slices"
	"strings"
	"unsafe"
)

// nativeBookmarks are the folders in Finder's sidebar Favorites, in Finder's
// order.
func nativeBookmarks(string) []bookmark {
	raw := C.xfpFavorites()
	if raw == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(raw))
	return withoutPackages(parseRecords(C.GoString(raw)))
}

// withoutPackages drops the packages among the favorites (an app dragged into
// the sidebar): Finder opens those rather than browsing them, and the
// listing shows them as single items.
func withoutPackages(bookmarks []bookmark) []bookmark {
	return slices.DeleteFunc(bookmarks, func(b bookmark) bool {
		return isPackageDir(b.path, filepath.Base(b.path))
	})
}

// userDirs is empty: the standard folders live in home under their usual
// names (Finder localises them for display only).
func userDirs(string) map[string]string { return nil }

// isPackageDir reports whether the folder at path is a package. Packages
// always have an extension, which spares the lookup for most folders.
func isPackageDir(path, name string) bool {
	if !strings.Contains(strings.TrimPrefix(name, "."), ".") {
		return false
	}
	cs := C.CString(path)
	defer C.free(unsafe.Pointer(cs))
	return C.xfpIsPackage(cs) != 0
}
