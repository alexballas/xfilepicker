package dialog

import (
	"fmt"
	"math"
	"mime"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// The footer is the dialog's status bar. On the left it says what the
// confirm button will act on (the selection, or what is in the folder); a
// save dialog has its labelled name field there instead. On the right are
// the file type chip, Cancel and a confirm button that says what it does.

const (
	// maxSaveNameWidth keeps the name field from stretching across a wide
	// dialog, where its text would sit far from the buttons.
	maxSaveNameWidth float32 = 420
	minSaveNameWidth float32 = 160
)

// makeFooter builds the footer row.
func (f *fileDialog) makeFooter() *fyne.Container {
	f.open = f.newFooterButton(lang.L("Open"), widget.HighImportance, func() {
		f.handleConfirmTapped()
		// Still open (a folder was entered, or Save asks first): the click
		// cleared the focus, so hand the keyboard back.
		f.ensureFocus()
	})
	f.open.Disable()
	f.dismiss = f.newFooterButton(f.dismissLabel(), widget.MediumImportance, f.cancel)

	f.filterChip = f.newFooterButton("", widget.LowImportance, nil)
	f.filterChip.Icon = theme.MenuDropDownIcon()
	f.filterChip.IconPlacement = widget.ButtonIconTrailingText
	f.filterChip.tip = lang.L("File Type")
	f.filterChip.OnTapped = func() { f.showMenuAbove(f.filterMenu(), f.filterChip) }
	f.syncFilterChip()

	var center fyne.CanvasObject
	if !f.isSaveMode() {
		f.fileName = widget.NewLabel("")
		f.fileName.Truncation = fyne.TextTruncateEllipsis
		f.status = newStatusBar(f.fileName)
		center = f.status
	} else {
		f.saveName = newDialogEntry()
		f.saveName.SetPlaceHolder(lang.L("File Name"))
		f.saveName.OnChanged = func(text string) {
			f.saveErr = ""
			if looksLikeFileName(text) {
				f.lastSaveName = text
			}
			f.revealSaveName()
			f.updateFooter()
		}
		f.saveName.OnSubmitted = func(string) { f.confirm() }
		f.saveName.onFocusGained = func() {
			// The name is what Save acts on again (see footerState).
			f.nameActive = true
			f.updateFooter()
		}
		f.saveName.onEscape = f.handleEscape
		f.saveName.onShortcut = f.handleShortcut
		f.saveName.onKey = f.handleTextKey
		if f.defaultSaveName != "" {
			f.saveName.SetText(f.defaultSaveName)
		}
		f.saveHint = widget.NewLabel("")
		f.saveHint.Truncation = fyne.TextTruncateEllipsis
		// The warning and error colours are made readable on the footer
		// (the light theme's orange is 2.2:1 on white).
		row := &saveRowLayout{label: widget.NewLabel(lang.L("Name:")), entry: f.saveName, hint: f.saveHint,
			hintBox: container.NewThemeOverride(f.saveHint, readableTheme{})}
		f.saveRow = container.New(row, row.label, row.entry, row.hintBox)
		center = f.saveRow
	}
	f.open.minWidth = f.confirmWidth()
	return container.NewBorder(nil, nil, nil, container.NewHBox(f.filterChip, f.dismiss, f.open), center)
}

// footerState is what the footer shows for the current folder, selection
// and save name. It is computed from cached entries, never with I/O (except
// for a typed save path, whose folder is checked on disk).
type footerState struct {
	// icon picks the status icon (nil for none) each time it is drawn, so
	// the kind colours follow a light/dark switch.
	icon               func() fyne.Resource
	primary, secondary string

	confirm string
	enabled bool

	// Save mode: a note beside the name field, coloured by importance.
	hint           string
	hintImportance widget.Importance
}

// updateFooter brings the status line, the confirm button and the save hint
// up to date.
func (f *fileDialog) updateFooter() {
	if f.open == nil || f.fileList == nil {
		return
	}
	s := f.footerState()
	if f.confirmText != "" {
		s.confirm = f.confirmText
	}
	if f.open.Text != s.confirm {
		f.open.SetText(s.confirm)
	}
	setEnabled(f.open, s.enabled)
	if f.status != nil {
		f.status.set(s.icon, s.primary, s.secondary)
	}
	if f.saveHint != nil && (f.saveHint.Text != s.hint || f.saveHint.Importance != s.hintImportance) {
		f.saveHint.Importance = s.hintImportance
		f.saveHint.SetText(s.hint)
		f.saveRow.Refresh() // the field gives the note room
	}
}

func (f *fileDialog) footerState() footerState {
	switch {
	case f.isSaveMode():
		return f.saveFooterState()
	case f.isFolderMode():
		return f.folderFooterState()
	}
	return f.openFooterState()
}

// openFooterState: nothing selected, the folder's item count; one item, its
// name, size and kind; several, how many and their total size. Open acts on
// the selected files; folders in a mixed selection are left out (and said
// so), and a single folder is entered.
func (f *fileDialog) openFooterState() footerState {
	s := footerState{confirm: lang.L("Open")}
	sel := f.selectionInOrder()
	switch len(sel) {
	case 0:
		s.secondary = f.itemCountText()
		return s
	case 1:
		e := f.fileList.entry(sel[0])
		s.icon = func() fyne.Resource { return entryStatusIcon(e) }
		s.primary, s.enabled = e.name, true
		if e.isDir {
			s.secondary = kindFor(e)
		} else {
			s.secondary = joinStatus(sizeFor(e), kindFor(e))
		}
		return s
	}

	// Folders and packages (macOS) are left out of a multiple open.
	files, folders, packages, size := 0, 0, 0, int64(0)
	for _, u := range sel {
		switch e := f.fileList.entry(u); {
		case e.isDir:
			folders++
		case e.isPackage:
			packages++
		default:
			files++
			size += e.size
		}
	}
	s.primary = fmt.Sprintf(lang.L("%d items selected"), len(sel))
	if files == 0 {
		s.secondary = lang.L("Select files to open")
		return s
	}
	s.secondary = formatSize(size)
	if folders > 0 {
		s.secondary = joinStatus(s.secondary, countLabel(folders, lang.L("1 folder ignored"), lang.L("%d folders ignored")))
	}
	if packages > 0 {
		s.secondary = joinStatus(s.secondary, countLabel(packages, lang.L("1 package ignored"), lang.L("%d packages ignored")))
	}
	s.enabled = true
	if files > 1 {
		s.confirm = fmt.Sprintf(lang.L("Open %d Files"), files)
	}
	return s
}

// itemCountText describes what the folder shows: "6 items · 8 filtered ·
// 2 hidden" (what the file type filter and hidden files leave out), or
// "3 of 15 items" while searching. An empty listing has no count: its
// content state already says why.
func (f *fileDialog) itemCountText() string {
	fl := f.fileList
	if f.lastLoadErr != nil || !f.listed || len(fl.files) == 0 {
		return ""
	}
	if fl.activeFilter != "" {
		return fmt.Sprintf(lang.L("%d of %d items"), len(fl.filtered), len(fl.files))
	}
	text := countLabel(len(fl.files), lang.L("1 item"), lang.L("%d items"))
	if out := f.lastSnapshot.filteredOut; out > 0 {
		text = joinStatus(text, fmt.Sprintf(lang.L("%d filtered"), out))
	}
	if hidden := f.lastSnapshot.hiddenCount; hidden > 0 && !f.showHidden {
		text = joinStatus(text, fmt.Sprintf(lang.L("%d hidden"), hidden))
	}
	return text
}

// folderFooterState names the folder Choose Folder returns: the selected
// one, or the folder being shown.
func (f *fileDialog) folderFooterState() footerState {
	s := footerState{
		confirm:   lang.L("Choose Folder"),
		enabled:   f.dir != nil,
		icon:      folderStatusIcon,
		secondary: lang.L("Current folder"),
	}
	if f.dir != nil {
		s.primary = folderName(f.dir)
	}
	if sel := f.selectionInOrder(); len(sel) == 1 {
		if e := f.fileList.entry(sel[0]); e.isDir {
			s.primary, s.secondary = e.name, lang.L("Selected folder")
		}
	}
	return s
}

// saveFooterState checks the typed name. The confirm button reads Open when
// it would open a folder rather than save: the name is an existing folder,
// or a folder was picked in the listing after the name was last edited.
func (f *fileDialog) saveFooterState() footerState {
	s := footerState{confirm: lang.L("Save")}
	if f.saveName == nil {
		return s
	}
	if f.selectedFolderToOpen() != nil {
		s.confirm, s.enabled = lang.L("Open"), true
		return s
	}
	c := f.checkSaveName(f.saveName.Text)
	f.shownSaveCheck = c
	s.enabled = !c.empty && c.err == nil
	switch {
	case f.saveErr != "":
		s.hint, s.hintImportance = f.saveErr, widget.DangerImportance
	case c.err != nil:
		s.hint, s.hintImportance = c.err.Error(), widget.DangerImportance
	case c.folder:
		s.confirm = lang.L("Open")
		if c.base != "" {
			s.hint, s.hintImportance = fmt.Sprintf(lang.L("“%s” is a folder"), c.base), widget.WarningImportance
		}
	case c.replaces:
		s.hint, s.hintImportance = lang.L("Replaces existing file"), widget.WarningImportance
	}
	return s
}

// selectedFolderToOpen is the folder a save dialog's confirm button enters:
// the single selected folder, when it was picked after the name was last
// focused. The flag, not the focus, decides: clicking the button itself
// takes the focus away from the name field first.
func (f *fileDialog) selectedFolderToOpen() *fileEntry {
	if f.nameActive {
		return nil
	}
	if sel := f.selectionInOrder(); len(sel) == 1 {
		if e := f.fileList.entry(sel[0]); e.isDir {
			return e
		}
	}
	return nil
}

// confirmWidth is the widest label the confirm button can show in this
// dialog, so a label change never moves Cancel.
func (f *fileDialog) confirmWidth() float32 {
	labels := []string{lang.L("Open")}
	switch {
	case f.confirmText != "":
		labels = []string{f.confirmText}
	case f.isFolderMode():
		labels = []string{lang.L("Choose Folder")}
	case f.isSaveMode():
		labels = append(labels, lang.L("Save"))
	case f.allowMultiple:
		labels = append(labels, fmt.Sprintf(lang.L("Open %d Files"), 88))
	}
	var w float32
	for _, l := range labels {
		b := &widget.Button{Text: l, Importance: widget.HighImportance}
		w = max(w, b.MinSize().Width)
	}
	return w
}

// joinStatus joins the non-empty parts of a status line with middle dots.
func joinStatus(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" && p != noValue {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " · ")
}

// entryStatusIcon is the small icon in front of a single selection.
func entryStatusIcon(e *fileEntry) fyne.Resource {
	if e.isDir {
		return folderStatusIcon()
	}
	return kindIcon(e)
}

func folderStatusIcon() fyne.Resource {
	return theme.NewColoredResource(theme.FolderIcon(), theme.ColorNamePrimary)
}

// File type chip.

// activeFilter is the file type filter the listing applies: none once the
// user chose All Files.
func (f *fileDialog) activeFilter() storage.FileFilter {
	if f.filterDisabled {
		return nil
	}
	return f.extensionFilter
}

// syncFilterChip shows the chip while a filter is set (never in a folder
// dialog, where files are only shown, muted) and names what it shows.
func (f *fileDialog) syncFilterChip() {
	if f.filterChip == nil {
		return
	}
	if f.extensionFilter == nil || f.isFolderMode() {
		f.filterChip.Hide()
		return
	}
	label := filterLabel(f.extensionFilter)
	if f.filterDisabled {
		label = lang.L("All Files")
	}
	f.filterChip.hint = ""
	if label != filterDescription(f.extensionFilter) && !f.filterDisabled {
		f.filterChip.hint = filterDescription(f.extensionFilter)
	}
	f.filterChip.SetText(label)
	f.filterChip.Show()
}

// filterMenu offers the dialog's filter and All Files.
func (f *fileDialog) filterMenu() *fyne.Menu {
	only := fyne.NewMenuItem(filterDescription(f.extensionFilter), func() { f.setFilterDisabled(false) })
	only.Checked = !f.filterDisabled
	all := fyne.NewMenuItem(lang.L("All Files"), func() { f.setFilterDisabled(true) })
	all.Checked = f.filterDisabled
	return fyne.NewMenu("", only, all)
}

// setFilterDisabled lifts (or restores) the file type filter and reloads.
func (f *fileDialog) setFilterDisabled(off bool) {
	if f.filterDisabled == off {
		return
	}
	f.filterDisabled = off
	f.filterGen++
	f.syncFilterChip()
	f.reload()
}

// maxChipExtensions is how many extensions the chip spells out.
const maxChipExtensions = 3

// filterLabel is the chip's short name for filter: "Images (.png, .jpg)",
// ".srt", ".go, .mod, .sum +2".
func filterLabel(filter storage.FileFilter) string {
	return describeFilter(filter, maxChipExtensions)
}

// filterDescription names filter in full, for its menu item and tooltip.
func filterDescription(filter storage.FileFilter) string {
	return describeFilter(filter, 0)
}

// commonFamily is the MIME family ("image", "audio", ...) every type shares,
// or "" when they differ; mimeOf gives each type's MIME type.
func commonFamily(types []string, mimeOf func(string) string) string {
	family := ""
	for i, t := range types {
		main, _, _ := strings.Cut(mimeOf(t), "/")
		if i > 0 && main != family {
			return ""
		}
		family = main
	}
	return family
}

// describeFilter names filter, listing at most limit of its extensions or
// MIME types (all of them when limit is 0). A filter whose types are all
// pictures, sounds or videos is named after them.
func describeFilter(filter storage.FileFilter, limit int) string {
	var types []string
	family := ""
	switch ff := filter.(type) {
	case *storage.ExtensionFileFilter:
		types = ff.Extensions
		family = commonFamily(types, func(ext string) string {
			if imageExtensions[strings.ToLower(strings.TrimPrefix(ext, "."))] {
				return "image"
			}
			return mime.TypeByExtension(ext)
		})
	case *storage.MimeTypeFileFilter:
		types = ff.MimeTypes
		family = commonFamily(types, func(t string) string { return t })
	default:
		return lang.L("Filtered")
	}
	if len(types) == 0 {
		return lang.L("Filtered")
	}

	shown := types
	more := ""
	if limit > 0 && len(types) > limit {
		shown = types[:limit]
		more = fmt.Sprintf(" +%d", len(types)-limit)
	}
	list := strings.Join(shown, ", ") + more
	name := map[string]string{
		"image": lang.L("Images"),
		"audio": lang.L("Audio Files"),
		"video": lang.L("Videos"),
	}[family]
	if name == "" {
		return list
	}
	return name + " (" + list + ")"
}

// labelWidth is the width l needs to show its text without an ellipsis.
// Label truncates to a whole number of pixels, so the text width is rounded
// up.
func labelWidth(l *widget.Label) float32 {
	text := fyne.MeasureText(l.Text, theme.TextSize(), l.TextStyle).Width
	return float32(math.Ceil(float64(text))) + 1 + 2*theme.InnerPadding()
}

// fitStatusDetails shortens details ("33 items · 7 filtered · 2 hidden") to
// width: whole trailing parts go first, then the last part left is cut with
// an ellipsis.
func fitStatusDetails(details string, width float32, measure func(string) float32) string {
	if details == "" || measure(details) <= width {
		return details
	}
	parts := strings.Split(details, " · ")
	for len(parts) > 1 {
		parts = parts[:len(parts)-1]
		if t := strings.Join(parts, " · "); measure(t) <= width {
			return t
		}
	}
	if measure(ellipsis) > width {
		return ""
	}
	return strings.TrimRight(fitPrefixByWidth(parts[0], width-measure(ellipsis), measure), " ") + ellipsis
}

// statusBar is the footer's summary line: an optional icon, the primary
// text (a name, or a count of selected items), shortened with an ellipsis
// when space is short, and muted details after it.
type statusBar struct {
	widget.BaseWidget
	iconFor   func() fyne.Resource
	icon      *widget.Icon
	primary   *widget.Label
	secondary *canvas.Text
	// details is the full secondary text; secondary shows as much of it as
	// fits.
	details string
}

func newStatusBar(primary *widget.Label) *statusBar {
	s := &statusBar{
		icon:      widget.NewIcon(nil),
		primary:   primary,
		secondary: canvas.NewText("", mutedText()),
	}
	s.icon.Hide()
	s.ExtendBaseWidget(s)
	return s
}

// set shows the icon iconFor picks (none when nil), primary and secondary.
func (s *statusBar) set(iconFor func() fyne.Resource, primary, secondary string) {
	s.iconFor = iconFor
	if s.primary.Text != primary {
		s.primary.SetText(primary)
	}
	s.details = secondary
	s.Refresh()
}

func (s *statusBar) CreateRenderer() fyne.WidgetRenderer {
	return &statusBarRenderer{s: s}
}

type statusBarRenderer struct {
	s *statusBar
}

func (r *statusBarRenderer) Layout(size fyne.Size) {
	s := r.s
	inner := theme.InnerPadding()
	x := inner // where the label's text would start
	if s.icon.Visible() {
		is := theme.IconInlineSize()
		s.icon.Resize(fyne.NewSquareSize(is))
		s.icon.Move(fyne.NewPos(x, (size.Height-is)/2))
		x += is + theme.Padding()
	}

	// The details yield to the primary text down to a third of the bar, then
	// drop their last parts ("· 2 hidden") and are shortened, so they never
	// run into the buttons beside the bar.
	gap := float32(0)
	if s.primary.Text != "" {
		gap = theme.Padding() * 2
	}
	room := size.Width - (x - inner) - gap
	if s.primary.Text != "" {
		room = max(room-labelWidth(s.primary)+2*inner, room/3)
	}
	style := s.secondary.TextStyle
	s.secondary.Text = fitStatusDetails(s.details, max(room-inner, 0), func(t string) float32 {
		return fyne.MeasureText(t, s.secondary.TextSize, style).Width
	})
	secSize := s.secondary.MinSize()
	if s.primary.Text != "" {
		// The label pads its text on both sides; the secondary text follows
		// the label's natural width.
		natural := labelWidth(s.primary)
		w := max(0, min(natural, size.Width-(x-inner)-secSize.Width-gap+inner))
		lh := s.primary.MinSize().Height
		s.primary.Move(fyne.NewPos(x-inner, (size.Height-lh)/2))
		s.primary.Resize(fyne.NewSize(w, lh))
		x += w - 2*inner
	} else {
		s.primary.Resize(fyne.NewSize(0, 0))
	}
	s.secondary.Move(fyne.NewPos(x+gap, (size.Height-secSize.Height)/2))
	s.secondary.Resize(secSize)
}

func (r *statusBarRenderer) MinSize() fyne.Size {
	return fyne.NewSize(theme.InnerPadding()*2, r.s.primary.MinSize().Height)
}

func (r *statusBarRenderer) Refresh() {
	s := r.s
	if s.iconFor == nil {
		s.icon.Hide()
	} else {
		if icon := s.iconFor(); s.icon.Resource == nil || s.icon.Resource.Name() != icon.Name() {
			s.icon.SetResource(icon)
		}
		s.icon.Show()
	}
	s.secondary.Color = mutedText()
	s.secondary.TextSize = theme.TextSize()
	r.Layout(s.Size())
	s.secondary.Refresh()
	s.icon.Refresh()
	s.primary.Refresh()
}

func (r *statusBarRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.s.icon, r.s.primary, r.s.secondary}
}

func (r *statusBarRenderer) Destroy() {}

// saveRowLayout places a save dialog's "Name:" label, the name field (at
// most maxSaveNameWidth wide) and the note after it. The field gives way to
// a note that would not fit, down to minSaveNameWidth.
type saveRowLayout struct {
	label   *widget.Label
	entry   *dialogEntry
	hint    *widget.Label
	hintBox fyne.CanvasObject // hint, under readableTheme
}

func (l *saveRowLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	gap := theme.Padding()
	center := func(o fyne.CanvasObject, x, w float32) {
		h := o.MinSize().Height
		o.Move(fyne.NewPos(x, (size.Height-h)/2))
		o.Resize(fyne.NewSize(w, h))
	}
	lw := l.label.MinSize().Width
	center(l.label, 0, lw)

	avail := size.Width - lw - gap
	ew := min(avail, maxSaveNameWidth)
	if l.hint.Text != "" {
		if natural := labelWidth(l.hint); avail-ew-gap < natural {
			ew = min(avail, max(minSaveNameWidth, avail-gap-natural))
		}
	}
	center(l.entry, lw+gap, ew)
	x := lw + gap + ew + gap
	center(l.hintBox, x, max(0, size.Width-x))
}

func (l *saveRowLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	h := max(l.label.MinSize().Height, l.entry.MinSize().Height)
	return fyne.NewSize(l.label.MinSize().Width+theme.Padding()+minSaveNameWidth, h)
}
