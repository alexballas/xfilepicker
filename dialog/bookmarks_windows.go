//go:build windows && cgo

package dialog

/*
#cgo LDFLAGS: -lole32 -lshell32 -lpropsys
#define COBJMACROS
#include <windows.h>
#include <shobjidl.h>
#include <propsys.h>
#include <stdlib.h>
#include <wchar.h>

static const GUID xfpBHIDEnumItems = {0x94f60519, 0x2850, 0x4924, {0xaa, 0x5a, 0xd1, 0x5e, 0x84, 0x86, 0x80, 0x39}};
static const IID xfpIIDShellItem = {0x43826d1e, 0xe718, 0x42ee, {0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}};
static const IID xfpIIDShellItem2 = {0x7e9fb0d3, 0x919f, 0x4307, {0xab, 0x2e, 0x9b, 0x18, 0x60, 0x31, 0x0c, 0x93}};
static const IID xfpIIDEnumShellItems = {0x70629033, 0xe363, 0x4a28, {0xa5, 0x67, 0x0d, 0xb7, 0x80, 0x06, 0xe6, 0xd7}};

static void xfpAppend(wchar_t **buf, size_t *len, size_t *cap, const wchar_t *s, wchar_t sep) {
	size_t n = s ? wcslen(s) : 0;
	if (*len + n + 2 > *cap) {
		*cap = (*len + n + 2) * 2;
		*buf = realloc(*buf, *cap * sizeof(wchar_t));
	}
	if (n) memcpy(*buf + *len, s, n * sizeof(wchar_t));
	*len += n;
	(*buf)[(*len)++] = sep;
	(*buf)[*len] = 0;
}

// xfpQuickAccess lists the folders pinned to Quick Access, in Explorer's
// order, as "path\x1fname\x1e" records (UTF-16). Recent and frequent items
// are skipped; so is anything without a file system path. The caller frees
// the result.
static wchar_t *xfpQuickAccess(void) {
	HRESULT init = CoInitializeEx(NULL, COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE);
	wchar_t *buf = NULL;
	size_t len = 0, cap = 0;
	PROPERTYKEY pinnedKey;
	IShellItem *quickAccess = NULL;
	IEnumShellItems *items = NULL;
	if (FAILED(PSGetPropertyKeyFromName(L"System.Home.IsPinned", &pinnedKey))) goto done;
	if (FAILED(SHCreateItemFromParsingName(L"shell:::{679f85cb-0220-4080-b29b-5540cc05aab6}", NULL,
			&xfpIIDShellItem, (void **)&quickAccess))) goto done;
	if (FAILED(IShellItem_BindToHandler(quickAccess, NULL, &xfpBHIDEnumItems, &xfpIIDEnumShellItems, (void **)&items))) goto done;

	IShellItem *item;
	while (IEnumShellItems_Next(items, 1, &item, NULL) == S_OK) {
		BOOL pinned = FALSE;
		IShellItem2 *item2 = NULL;
		if (SUCCEEDED(IShellItem_QueryInterface(item, &xfpIIDShellItem2, (void **)&item2))) {
			if (FAILED(IShellItem2_GetBool(item2, &pinnedKey, &pinned))) pinned = FALSE;
			IShellItem2_Release(item2);
		}
		SFGAOF attrs = 0;
		IShellItem_GetAttributes(item, SFGAO_FOLDER, &attrs);
		LPWSTR path = NULL, name = NULL;
		if (pinned && (attrs & SFGAO_FOLDER) && SUCCEEDED(IShellItem_GetDisplayName(item, SIGDN_FILESYSPATH, &path))) {
			IShellItem_GetDisplayName(item, SIGDN_NORMALDISPLAY, &name);
			xfpAppend(&buf, &len, &cap, path, 0x1f);
			xfpAppend(&buf, &len, &cap, name, 0x1e);
			CoTaskMemFree(path);
			CoTaskMemFree(name);
		}
		IShellItem_Release(item);
	}

done:
	if (items) IEnumShellItems_Release(items);
	if (quickAccess) IShellItem_Release(quickAccess);
	if (SUCCEEDED(init)) CoUninitialize();
	return buf;
}
*/
import "C"

import (
	"runtime"
	"time"
	"unsafe"
)

// quickAccessTimeout bounds the Quick Access lookup, which goes through the
// shell and could stall on a pinned network folder.
const quickAccessTimeout = 2 * time.Second

// nativeBookmarks are the folders pinned to Quick Access in Explorer. The
// standard folders pinned there by default are dropped by the sidebar as
// duplicates of its places.
func nativeBookmarks(string) []bookmark {
	result := make(chan []bookmark, 1)
	go func() {
		// COM is initialised per OS thread.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		raw := C.xfpQuickAccess()
		if raw == nil {
			result <- nil
			return
		}
		defer C.free(unsafe.Pointer(raw))
		result <- parseRecords(windowsString((*uint16)(unsafe.Pointer(raw))))
	}()
	select {
	case b := <-result:
		return b
	case <-time.After(quickAccessTimeout):
		return nil
	}
}
