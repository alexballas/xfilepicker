package dialog

import (
	fyne "github.com/alexballas/refyne/v2"
	fdialog "github.com/alexballas/refyne/v2/dialog"
	"github.com/alexballas/refyne/v2/storage"
)

// ViewLayout can be passed to SetView() to set the view of
// a FileDialog
type ViewLayout int

const (
	// 0 is no view: ListView and GridView keep the values saved in
	// preferences.
	_ ViewLayout = iota
	// ListView lists files in a vertical list
	ListView
	// GridView lists files in a grid
	GridView
)

const (
	fileIconSize       = 64
	fileInlineIconSize = 24
	fileIconCellWidth  = fileIconSize * 1.9 // room for two lines of a typical name
	viewLayoutKey      = "fyne:fileDialogViewLayout"
	ffmpegPathKey      = "fyne:fileDialogFFmpegPath"
	showHiddenKey      = "fyne:fileDialogShowHidden"
	zoomLevelKey       = "fyne:fileDialogZoomLevel"
	sortOrderKey       = "xfilepicker:sortOrder"
	foldersFirstKey    = "xfilepicker:foldersFirst"
	// lastFolderKey is suffixed with the mode (open, save or folder); see
	// fileDialog.rememberFolder.
	lastFolderKey = "xfilepicker:lastFolder:"
)

// FileDialog is the dialog the New* constructors return. They keep
// returning refyne's dialog.Dialog for compatibility, so assert to reach
// the rest:
//
//	d := dialog.NewFileSave(onSave, w).(dialog.FileDialog)
//	d.SetFileName("report.txt")
//	d.Show()
type FileDialog interface {
	fdialog.Dialog

	// SetLocation sets the folder the dialog shows; before Show, it is the
	// folder the dialog opens in (instead of the remembered one).
	SetLocation(dir fyne.ListableURI)
	// SetFilter shows only the files the filter matches. The footer offers
	// "All Files" to lift it.
	SetFilter(filter storage.FileFilter)
	// SetFileName suggests the name of the file to save.
	SetFileName(name string)
	// SetView picks the grid or the list.
	SetView(view ViewLayout)
	// SetConfirmText replaces the confirm button's label ("Open", "Save",
	// "Choose Folder") in every state.
	SetConfirmText(text string)
	// SetTitleText replaces the title shown at the left of the toolbar.
	SetTitleText(text string)
	// SetRememberLocation controls whether the dialog opens in the folder
	// last confirmed in a dialog of the same kind (the default), or in the
	// home folder.
	SetRememberLocation(remember bool)
}

// FilePicker is the dialog's control interface: what the file list calls,
// plus the setters host apps reach through it. FileDialog is the
// documented way to configure a dialog.
type FilePicker interface {
	SetLocation(dir fyne.ListableURI)
	Refresh()
	SetView(view ViewLayout)
	GetView() ViewLayout
	Select(id int)
	SelectMultiple(ids []int)
	ToggleSelection(id int)
	ExtendSelection(id int)
	IsSelected(uri fyne.URI) bool
	OpenSelection()
	CopyPath(uri fyne.URI)
	SetFilter(filter storage.FileFilter)
	IsMultiSelect() bool
	ShowMenu(menu *fyne.Menu, pos fyne.Position, obj fyne.CanvasObject)
	DismissMenu()
}
