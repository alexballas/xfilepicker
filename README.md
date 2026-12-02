# xfilepicker

`xfilepicker` is an enhanced file selection dialog for [refyne](https://github.com/alexballas/refyne), designed to provide a more powerful and responsive experience than the default toolkit's file picker.

## Goals

While refyne's default picker is excellent for general use, `xfilepicker` is an extended version designed for applications with specialized needs, particularly around high-performance media management and persistent caching.

## Key Features & Enhancements
*   **Complete Modifier Support**: Fully supports `Ctrl+Click` (`⌘-Click` on macOS; additive), `Shift+Click` (range), and `Drag-Select`. Clicking the empty space beside the items deselects them.
*   **Drag-and-Drop Selection**: Intuitive marquee selection. Click and drag on the background to draw a rectangle and select multiple files at once. Supports scrolling and precise intersection with grid items; hold `Ctrl` (`⌘` on macOS) or `Shift` to add to the selection. A drag only starts after a few pixels, so a slightly shaky click or double-click still counts as one.
*   **Flexible API**: Easily toggle between single-file and multiple-file selection via a simple boolean flag.

### 2. Intelligent Thumbnail Management
*   **Persistent Disk Cache**: Thumbnails are cached on disk (under `os.UserCacheDir()/xfilepicker`), keyed by a SHA256 of the path, size and modification time, so looking one up never reads the file itself. No more waiting for regeneration between app restarts.
*   **Instant Load Architecture**: A byte-bounded in-memory LRU (`MaxMemoryCacheBytes`, 64MB by default) serves recently seen thumbnails with zero delay; everything else is fetched by a small pool of background workers that check the disk cache first.
*   **Scroll-Aware Queue**: Requests are deduplicated per file, served newest first, and cancelled when a cell scrolls away or the folder changes, so fast scrolling through thousands of images only works on what is on screen. `ThumbnailManager.Request` exposes the same pipeline to host apps.
*   **LRU Eviction**: Automatically manages disk space (soft limits of 500MB or 20,000 files), cleaning up old entries on startup.

### 3. Rich Media Support
*   **Image Previews**: JPEG, PNG, GIF, WebP and BMP, scaled to 256px for sharp results at any zoom level and on HiDPI screens. JPEG EXIF orientation is honoured, and transparency is kept. Images over 60 megapixels or 80MB keep their file icon.
*   **Video Previews**: Generates thumbnails for video files (`.mp4`, `.mkv`, `.avi`, `.webm`, `.mov`) using FFmpeg, with an 8 second limit per file; files that fail are not retried for 10 minutes unless they change.
*   **Audio Artwork**: Shows embedded cover art or folder artwork (`cover.jpg`, `folder.png`, ...) for audio files.
*   **True Aspect Ratio**: Thumbnails keep their exact shape, with no letterbox bars, and sit on a common baseline above their names.
*   **Configurable FFmpeg**: FFmpeg is found on `PATH` automatically; call `SetFFmpegPath` to use a specific binary.

### 4. Advanced UX & Design
*   **One Header Row**: Back, Forward and Up, a path bar, search, a sort button that reads like "Name ↑", a Grid|List toggle that shows the current view, and a ⋮ menu (Show Hidden Files, zoom, New Folder). Icon buttons explain themselves, with their shortcut, in a tooltip.
*   **History**: Back and Forward return to each folder as you left it (selection, keyboard cursor and scroll position). Up selects the folder you came from. A folder that cannot be opened never enters the history.
*   **Path Bar**: Flat, clickable crumbs from Home (or the root, a drive or a `\\server\share` on Windows) to the current folder, which always stays visible. Ancestors that do not fit fold into a "…" menu.
*   **Sidebar**: Places (Home and the standard folders, wherever the system keeps them: the XDG user-dirs on Linux, Known Folders on Windows, so a Desktop moved to OneDrive is followed), Bookmarks (the folders you pinned in your file manager, read-only: GTK / Nautilus bookmarks on Linux and BSD, Finder's sidebar Favorites on macOS, folders pinned to Quick Access on Windows) and Devices (the computer, mounted volumes, and Windows drives named as Explorer names them: "Local Disk (C:)", "Backup (D:)", "USB Drive (E:)", a network drive by its share) under quiet section headers. The place you are in is highlighted, also from inside it (Pictures while you are in Pictures/2024), whichever way you got there. Locations are looked up in the background, so a slow or hung network mount never delays the dialog: it appears muted once the rest is shown. Hover a row for its path; `Shift+Tab` from the files (or `Tab` from the header) moves to the sidebar, to move with the arrows and open with Enter.
*   **macOS packages**: apps, Photos libraries and other packages are shown, sorted and filtered as single items, as in Finder. Right-click one for **Show Package Contents** to browse inside it.
*   **Typed Locations**: Click empty space in the path bar, press `Ctrl+L` (`⌘L` on macOS), or just type `/` or `~`, to type a path. Return opens a folder; a file path opens its folder with the file selected (and opens it, hidden or not, or takes its name in a save dialog). A path in quotes, as Explorer's Copy as path gives it, is fine. A path that does not exist, or a file the type filter does not show, is flagged under the field; Escape puts the path bar back.
*   **Type-to-Search**: Simply start typing anywhere in the dialog to instantly focus the search bar and filter results. The top match is marked: Return opens it when it is the only one, and Down moves into the results.
*   **Adaptive Layout**: Below about 900px the title hides and search folds into a button that opens in place of the path bar; below about 560px the sidebar folds into a Places menu. The sidebar's width can be dragged on its 1px divider and is remembered.
*   **Zoomable Thumbnails**: Use the ⋮ menu, `Ctrl/Cmd + Scroll` or `Ctrl/Cmd` with `=`, `-` and `0` to zoom the grid and make thumbnails more visible.
*   **Readable Names**: Grid View wraps names onto two lines at word boundaries (spaces, `_`, `-`, `.`, camelCase), keeps the extension whole, and shortens long names in the middle (`a_very_long_fi…grid.tar.gz`).
*   **Details View**: List View shows aligned Name, Modified, Size and Kind columns under a header; click a column title to sort by it, and again to reverse. Columns give way, Kind first, as the dialog narrows.
*   **Clear Selection & Focus**: Rounded selection tiles, contiguous list selections drawn as one block, check badges when several files can be chosen, and a focus ring on the keyboard cursor while you navigate with the keyboard. Folders are accent coloured, and hidden or inaccessible items are drawn subdued. A folder dialog shows the files too, muted and unselectable, so you can tell the right folder by what is in it.
*   **Search Relevance**: Search results are "Smart Sorted" to prioritize files starting with your query.
*   **Rich Folder Visuals**: System folders (Desktop, Music, etc.) get an emblem on their folder icon, and custom folder covers (via `.background.png`) are supported using `fancyfs`.
*   **Localized**: Fully internationalized with support for refyne's `lang` package.
*   **Persistence**: Remembers your preferred view layout (Grid/List), sort order, zoom level, hidden file toggle, sidebar width, the last folder of each kind of dialog and the FFmpeg path across sessions.
*   **Context Menus Everywhere**: Right-click (or long-press, `Shift+F10`, the Menu key; `Control-Click` on macOS) an item in any mode for Open / Open Folder, Choose “folder” (folder dialogs), Use This Name (save dialogs), Copy Path and Copy Name. On a selection they act on all of it ("Copy 3 Paths"). Right-click the empty space for New Folder, Refresh, Sort By, View, Show Hidden Files, Select All and Copy Location. Menus show each command's shortcut, and copying is confirmed with a brief note. Paths are copied in the platform's own form, one per line (CRLF on Windows).
*   **Keyboard First**: The file view has the keyboard as soon as the dialog opens (the file name field in a save dialog), and keeps it after toolbar clicks, menus and clicks on empty chrome, so shortcuts always work. Escape closes one thing at a time: an open menu, the typed location, the search, and then the dialog.
*   **A Real Status Bar**: The footer says what the confirm button will act on: the folder's item count ("15 items · 2 hidden", "3 of 15 items" while searching), the full name, size and kind of a single selection, or "3 items selected · 12.4 MB". The confirm button says what it does ("Open", "Open 3 Files", "Choose Folder", "Save") and keeps its width, so Cancel never moves; a folder dialog's footer names the folder it will return.
*   **File Type Chip**: With `SetFilter`, a chip beside the buttons names the filter ("Images (.png, .jpg)") and offers All Files to lift it. When the filter hides everything, the empty state offers Show All Files.
*   **Kind Colours**: File icons are coloured by kind, in both views and in light and dark themes: images, audio, video, PDFs, text, code, archives, spreadsheets, documents and presentations each have their own hue.
*   **Save Dialog**: A labelled name field has the keyboard when the dialog opens, with the name's stem selected ("report" in "report.txt"), so typing replaces the name and keeps the extension. Problems show beside the field as you type (a character the file system refuses, a reserved Windows name, a name that is too long, a typed folder that does not exist), with Save disabled until they are fixed. When the name already exists, that file is selected and "Replaces existing file" shows before you press Save, which still asks first. The field accepts relative paths, absolute paths and `~`; a folder's name (or a folder picked in the listing) turns Save into Open, which enters the folder and keeps your file name.
*   **New Folder**: Suggests a free name ("New Folder 2"), selected, and checks it as you type. A save or folder dialog then enters the new folder; an open dialog selects it.
*   **Stays Current**: The shown folder is checked every two seconds; files another app adds, deletes or renames appear without `F5`, keeping the selection and scroll position. Windows directory junctions are followed like folder symlinks.
*   **Remembers Where You Were**: Each kind of dialog (open, save, folder) opens in the folder where one was last confirmed, unless the app sets a location. A folder that has since gone falls back to the home folder.

### Keyboard Shortcuts
| Action | Linux / Windows | macOS |
|---|---|---|
| Back / Forward | `Alt+←` / `Alt+→` | `⌘[` / `⌘]` |
| Parent folder | `Alt+↑` or `Backspace` | `⌘↑` or `⌫` |
| Type a location | `Ctrl+L`, or type `/` or `~` in the listing | `⌘L`, or type `/` or `~` in the listing |
| Search | start typing, or `Ctrl+F`; `↓` moves into the results | start typing, or `⌘F` |
| Move / select | arrows, `Home`, `End`, `Page Up/Down`; `Shift` extends the selection | same |
| Move without selecting | `Ctrl` + arrows, `Home`, `End`; `Ctrl+Space` toggles the item | `⌥` + arrows, `Home`, `End`; `⌥Space` toggles the item |
| Select all (multi-select) | `Ctrl+A` | `⌘A` |
| Open / enter folder | `Enter` | `↩` or `⌘↓` |
| Save (in the name field) | `Enter` | `↩` |
| Sidebar (after `Shift+Tab` from the files): move / open | `↑` `↓` `Home` `End` / `Enter` or `Space` | same, `↩` |
| Confirm (choose the selected folder in a folder dialog; in the location field, the typed path) | `Ctrl+Enter` | `⌘↩` |
| Context menu | `Shift+F10` or the Menu key | right-click or `⌃`-click |
| Copy the selected paths | `Ctrl+C` | `⌘C` |
| Show hidden files | `Ctrl+H` | `⇧⌘.` |
| Refresh | `F5` or `Ctrl+R` | `⌘R` |
| New folder (then `Enter` creates it, `Esc` cancels) | `Ctrl+Shift+N` | `⇧⌘N` |
| Grid / List view | `Ctrl+1` / `Ctrl+2` | `⌘1` / `⌘2` |
| Zoom in / out / reset | `Ctrl+=` / `Ctrl+-` / `Ctrl+0`, or `Ctrl + Scroll` | `⌘=` / `⌘-` / `⌘0`, or `⌘ + Scroll` |
| Close menu, location, search, then the dialog | `Esc` | `Esc` |

The dialog never registers shortcuts on your window's canvas, so your app's own shortcuts are untouched when it closes.

## Quick Start

```go
import "github.com/alexballas/xfilepicker/dialog"

// Open Multiple Files
dialog.ShowFileOpen(func(readers []fyne.URIReadCloser, err error) {
    if readers != nil {
        // Handle selection
    }
}, window, true)

// Open Single File
dialog.ShowFileOpen(func(readers []fyne.URIReadCloser, err error) {
    if readers != nil {
        // Handle selection
    }
}, window, false)

// Save File
dialog.ShowFileSave(func(writer fyne.URIWriteCloser, err error) {
    if writer != nil {
        // Write bytes and close
        _, _ = writer.Write([]byte("hello"))
        _ = writer.Close()
    }
}, window)
```

### More Options

The constructors return refyne's `dialog.Dialog`; assert `dialog.FileDialog` for the rest:

```go
d := dialog.NewFileSave(onSave, window).(dialog.FileDialog)
d.SetFileName("report.txt")    // the stem is selected when the dialog opens
d.SetFilter(storage.NewExtensionFileFilter([]string{".txt", ".md"}))
d.SetConfirmText("Export")     // instead of "Save" / "Open" / "Choose Folder"
d.SetTitleText("Export Report")
d.SetDismissText("Close")
d.SetOnClosed(func() { /* runs after the callback, however the dialog closed */ })
d.SetRememberLocation(false)   // always start in the home folder
d.Show()
```

`SetLocation` before `Show` chooses the starting folder and takes precedence over the remembered one. `SetFilter` filters run on a background goroutine, so a custom `storage.FileFilter` must be safe to call from one.

### Behaviour Notes
*   **Callbacks only report choices.** A save dialog's callback receives a writer or, on cancel, `(nil, nil)`. If creating the file fails, the dialog stays open and says why (beside the name field and in a banner) instead of passing the error to the callback. Likewise, if a file to open cannot be read, the open dialog stays and explains.
*   **Mixed selections.** In a multi-file open dialog, a selection of files and folders opens the files, in the order shown, and leaves the folders out (the footer says so). A single selected folder is entered. Readers are always returned in display order.
*   **Platform dialogs.** Under the `flatpak` build tag the desktop portal's native dialog is used, and on Android and iOS refyne's own file dialog. They keep the callbacks, the filter, the starting folder, the labels and `SetOnClosed` (still run after the callback), but the rest of the picker's behaviour does not apply: they report a file that cannot be created or read through the callback, the mobile dialog picks a single file, and the type chip, remembered folders and the other features above are the picker's own.

Examples:
* `go run examples/fileselector/main.go`
* `go run examples/folderselector/main.go`
* `go run examples/filesave/main.go`

## Requirements
*   **FFmpeg** (Optional: required for video thumbnails).
