# AGENTS.md

## Project Overview
`xfilepicker` is an enhanced file selection dialog for the [refyne](https://github.com/alexballas/refyne) toolkit. It acts as a drop-in replacement or upgrade for the standard refyne file dialog, focusing on performance, media handling (thumbnails), and advanced user interaction (multi-select, keyboard navigation).

## Key Architecture

### Core Logic (`dialog/`)
The primary logic resides in the `dialog` package.
- **`multiselect.go`**: The dialog core: constructors (`NewFileOpen`, `NewFileSave`, `NewFolderOpen`), layout, selection state and confirm handling.
- **`file_list.go` / `file_item.go`**: The grid and list views, keyboard and pointer selection (including Shift/Ctrl modifiers and marquee drag), and rendering of file items.
- **`dir_load.go` / `dirmodel.go`**: Asynchronous folder listing and the filtered, sorted entry model.
- **`toolbar.go`, `breadcrumb.go`, `footer.go`, `list_header.go`**: The header (navigation, path, search, sort, view, ⋮ menu), the column header and the footer.
- **`sidebar*.go`, `bookmarks*.go`, `darwin_native.go`**: Places, bookmarks and volumes, with per-platform sources.
- **`thumbnail_manager.go`**: The thumbnail request queue and workers; the caches live in `thumbnail_cache.go` and decoding/FFmpeg in `thumbnail_render.go`.

### Caching Strategy
- **Disk Cache**: Located in `os.UserCacheDir()/xfilepicker/thumbnails-v2`. Keys are a SHA256 of the absolute path, file size, mod time, cache version and thumbnail size, plus the folder's artwork sidecars for audio files (no content read). Opaque thumbnails are JPEG, transparent ones PNG.
- **Memory Cache**: "Zero-delay" rendering for recently viewed items.

### Features to Maintain
- **Multi-select**: Critical feature. Selection state lives in `dialog/multiselect.go`; the views' selection handling in `dialog/file_list.go`.
- **Right-Click Context Menu**: Primary interaction for per-item actions (`dialog/context_menu.go`). Dialog-wide options are in the header's ⋮ menu.
- **Resize Handling**: Popups are automatically dismissed on resize. This is handled by a custom `resizeLayout` in `multiselect.go` which uses `fyne.Do` to safely defer UI updates.
- **FFmpeg Integration**: Optional dependency for video thumbnails. Code checks for availability.
- **Responsiveness**: Heavy operations (IO, thumb generation) *must* be on background goroutines. UI updates *must* happen on the main thread (`container.Refresh()`, `widget.Refresh()`).
- **Safety**: When updating UI from layout callbacks (like `Resize`), always defer execution using `fyne.Do()` to avoid re-entrant layout panics.

## Development Guidelines

### 1. UI/UX
- **refyne Idioms**: Use standard refyne widgets (`widget.Label`, `widget.Icon`) where possible, but `xfilepicker` often uses custom rendering for performance in lists/grids.
- **Theme**: Respect `theme.Current()` changes.

### 2. Testing
- Run tests in `dialog/` package.
  ```bash
  go test ./dialog/...
  ```
- Ensure no regressions in thumbnail generation or selection state.

### 3. Common Pitfalls
- **Deadlocks**: Watch out for mutexes in the thumbnail manager.
- **Race Conditions**: UI updates from background threads must use `fyne.Do(...)` if not triggered by an event handler.

## Command Reference
- **Run Example**:
  ```bash
  go run examples/fileselector/main.go
  ```
