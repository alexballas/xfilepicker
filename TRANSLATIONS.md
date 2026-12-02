# xfilepicker Translation Keys

This extension uses standard refyne localization keys where possible, along with custom keys for specific functionality. Use `github.com/alexballas/refyne/v2/lang` to provide translations for these strings.

## Standard refyne Keys (Internal)
These keys are typically handled by the refyne toolkit if provided in your `translations/` directory.

- `Open`: The confirm button of an open dialog, and of a save dialog when it opens a folder; also the context menu item that opens a file.
- `Save`: The confirm button of a save dialog.
- `Cancel`: The dismiss button, and the Cancel button of the New Folder and Replace File? dialogs.
- `New Folder`: Title of the folder creation dialog, tooltip of its toolbar button, and the suggested name of a new folder ("New Folder 2" when taken).
- `Name`: The Name column title of the list view, and the sort button's field ("Name ↑").
- `Show Hidden Files`: Checkable item in the ⋮ (More Options) menu.

## Custom Extension Keys
These are specifically used by the xfilepicker extension.

- `Open File`, `Open Files`, `Choose Folder`, `Save File`: Dialog title at the left of the header (hidden in narrow dialogs), and the title of the Flatpak portal's window. `Choose Folder` is also the confirm button of a folder dialog.
- `Back`: Tooltip of the Back button.
- `Forward`: Tooltip of the Forward button.
- `Parent Folder`: Tooltip of the Up button.
- `Places`, `Bookmarks`, `Devices`: Section headers of the sidebar (drawn in capitals). `Places` is also the tooltip of the button that lists the sidebar's locations when the dialog is too narrow for the sidebar.
- `App Files`: Sidebar location holding the app's own documents.
- `Unavailable`: Tooltip hint of a sidebar location that does not answer (a network mount that hangs); the row is shown muted.
- `Enclosing Folders`: Tooltip of the "…" crumb that lists the folders the path bar has no room for.
- `No such file or folder`: Error shown under the location entry when the typed path does not exist.
- `Not a regular file`: Error shown under the location entry when the typed path is a FIFO, device or other special file.
- `“%s” is not a file type this dialog opens`: Error shown under the location entry when the typed file is hidden by the file type filter; `%s` is its name.
- `Search`: Tooltip of the search button in narrow dialogs, and the search box placeholder when the folder name does not fit.
- `Search in “%s”`: Search box placeholder; `%s` is the current folder's name.
- `Sort`: Tooltip of the sort button.
- `Sort By`: Submenu of the ⋮ menu holding the sort options, in dialogs too narrow for the sort button.
- `A to Z`, `Z to A`: Sort directions for names and kinds.
- `Oldest First`, `Newest First`: Sort directions for dates.
- `Smallest First`, `Largest First`: Sort directions for sizes.
- `Folders First`: Checkable item in the sort menu; lists folders before files.
- `Grid View`, `List View`: Tooltips of the Grid|List view toggle.
- `More Options`: Tooltip of the ⋮ menu button.
- `Zoom In`, `Zoom Out`, `Reset Zoom`: Items in the ⋮ menu.
- `New Folder…`: Item in the ⋮ menu (open mode) and in the context menu of the empty space beside the items; save and folder modes also have a toolbar button with the `New Folder` tooltip.
- `Loading…`: Shown over the listing while a slow folder is being read.
- `This folder is empty`: Title of the empty-folder state.
- `Only hidden items here`: Title shown when a folder only contains hidden items.
- `No matching files`: Title shown when the file type filter hides every file.
- `1 file hidden by the file type filter`: Caption under "No matching files" (one file).
- `%d files hidden by the file type filter`: Caption under "No matching files"; `%d` is the number of files.
- `No results for “%s”`: Title shown when the search matches nothing; `%s` is the search text.
- `Press Esc to clear the search`: Caption under the no-results title.
- `Clear Search`: Button in the no-results state, and tooltip of the search box's clear button.
- `Can’t open “%s”`: Title of the error state; `%s` is the folder name.
- `Can’t open “%s”: %s`: Error banner text; the folder name and the reason.
- `Try Again`: Button in the error state and banner.
- `Dismiss`: Button that closes the error banner.
- `Permission denied`: Reason a folder cannot be opened.
- `Folder not found`: Reason a folder cannot be opened.
- `Not a folder`: Reason a folder cannot be opened.
- `Modified`: Column title in the list view's header (modification date), the sort button's field, and the sort menu's.
- `Size`: Column title in the list view's header, and a sort field.
- `Kind`: Column title in the list view's header (file type), and a sort field.
- `Today %s`: Modification date of a file changed today; `%s` is the time ("14:05").
- `Yesterday %s`: Modification date of a file changed yesterday; `%s` is the time.
- `byte`: Size unit for a 1 byte file ("1 byte").
- `bytes`: Size unit for files under 1 KB ("842 bytes").
- `KB`, `MB`, `GB`, `TB`, `PB`: Decimal size units ("14.2 KB").
- `Folder`: Kind of a folder.
- `%s Image`: Kind of an image; `%s` is its format ("PNG").
- `Audio`: Kind of audio files.
- `Video`: Kind of video files.
- `PDF Document`: Kind of PDF files.
- `Plain Text`: Kind of `.txt` and `.log` files.
- `Markdown`: Kind of Markdown files.
- `Source Code`: Kind of program source files.
- `Archive`: Kind of compressed archives (`.zip`, `.tar.gz`, ...).
- `Spreadsheet`: Kind of spreadsheets.
- `Document`: Kind of word-processor documents.
- `Presentation`: Kind of presentations.
- `%s File`: Kind of any other file; `%s` is its extension in capitals ("JSON").
- `Home`: Sidebar location, and the first crumb of the path bar inside the home folder.
- `Computer`: Sidebar root location, and tooltip of the path bar's root crumb.
- `Local Disk`, `USB Drive`, `CD Drive`: Windows drives without a label, shown as "Local Disk (C:)".
- `Application`, `Package`: Kinds of macOS packages (an app; any other package, such as a Photos library).
- `Show Package Contents`: Context menu item of a macOS package, which opens it as a folder.
- `“%s” is a package. Use Show Package Contents to choose a file inside it.`: Banner when a macOS package is opened as a file.
- `Desktop`: Sidebar location.
- `Documents`: Sidebar location.
- `Downloads`: Sidebar location.
- `Music`: Sidebar location.
- `Pictures`: Sidebar location.
- `Videos`: Sidebar location.
- `Movies`: Sidebar location (macOS).
- `Open Folder`: Also the context menu item that enters a folder.
- `Choose “%s”`: Context menu item of a folder dialog that returns the folder; `%s` is its name.
- `Use This Name`: Context menu item of a save dialog that takes a file's name.
- `Select`, `Deselect`: Context menu items that add an item to, or drop it from, a multiple selection.
- `Copy Path`, `Copy Name`: Context menu items that copy the item's path or name.
- `Copy %d Paths`, `Copy %d Names`: The same for a selection of several items; `%d` is how many.
- `Path copied`, `%d paths copied`, `Name copied`, `%d names copied`: Brief confirmation after copying.
- `Refresh`: Item of the context menu of the empty space beside the items.
- `View`: Submenu of the same menu, holding `Grid` and `List`.
- `Grid`, `List`: The two views, in the View submenu.
- `Select All`: Item of the same menu, in dialogs that choose several files.
- `Copy Location`: Item of the same menu; copies the current folder's path.
- `Hidden files shown`, `Hidden files hidden`: Brief confirmation after toggling hidden files from the keyboard.
- `File`: Kind of a file without an extension (Makefile, .bashrc).

### Footer (status bar)
- `1 item`, `%d items`: How many items the folder shows when nothing is selected.
- `%d hidden`: Follows the item count when hidden files are not shown ("15 items · 2 hidden").
- `%d filtered`: Follows the item count when the file type filter leaves files out ("6 items · 8 filtered · 2 hidden").
- `%d of %d items`: The item count while searching: matches of all.
- `%d items selected`: Several selected items; their total size follows.
- `1 folder ignored`, `%d folders ignored`: Follows the total size when a selection to open includes folders, which Open leaves out.
- `1 package ignored`, `%d packages ignored`: The same for macOS packages (apps, Photos libraries) in a selection to open.
- `Select files to open`: Shown when only folders are selected in a dialog that opens files.
- `Current folder`, `Selected folder`: Follow the folder name in a folder dialog, saying which folder Choose Folder returns.
- `Open %d Files`: The confirm button when several files are selected.
- `File Type`: Tooltip of the file type chip, shown when the app set a filter.
- `All Files`: The chip's menu item that lifts the filter, and the chip's label once chosen.
- `Images`, `Audio Files`, `Videos`: Name a filter whose types are all pictures, sounds or videos ("Images (.png, .jpg)").
- `Filtered`: The chip's label for a custom filter that cannot be described.
- `Show All Files`: Button of the "No matching files" state; lifts the filter.

### Save dialog
- `Name:`: Label in front of the save dialog's name field.
- `File Name`: Placeholder of that field.
- `Replaces existing file`: Note beside the field when a file of that name exists.
- `“%s” is a folder`: Note beside the field when the name is a folder (the confirm button then opens it); `%s` is the name.
- `“%s” is a package`: Error beside the field when the name is a macOS package (an app, a Photos library), which can be neither saved over nor opened by name; `%s` is the name.
- `Folder “%s” doesn’t exist`: Error beside the field when a typed path's folder is missing; `%s` is its name.
- `Invalid file name`: Error beside the field when a typed path cannot be resolved.
- `Can’t save “%s”: %s`: Banner shown when saving fails; the file name and the reason.
- `Replace File?`: Title of the prompt shown before saving over an existing file.
- `“%s” already exists in “%s”. Replacing it will overwrite its contents.`: Text of that prompt; the file name and its folder.
- `Replace`: The prompt's confirm button.

### Names (save dialog and New Folder)
- `“%s” can’t be used in a name`: A character the file system does not allow (`/`, or on Windows `<>:"|?*` and control characters); `%s` is the character.
- `“%s” can’t be used as a name`: `.` or `..`.
- `“%s” is reserved by Windows`: A device name such as `CON` or `LPT1`.
- `Names can’t end with a dot or a space`: Windows only.
- `Name is too long`: Longer than 255 bytes.

### New Folder dialog
- `Folder Name`: Placeholder of the name field.
- `Create`: Confirm button.
- `A folder named “%s” already exists`, `A file named “%s” already exists`: The name is taken in the folder shown.
- `“%s” already exists`: The name is taken by an item the folder does not show (a hidden one).

## Implementation Details
Strings in the code are wrapped in `lang.L(string)` or `lang.X(id, string)`.
Example: `lang.L("Sort By")`
