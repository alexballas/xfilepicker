package dialog

import (
	"image"
	"strings"
	"time"
	"unicode"

	fyne "github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// fileItem is one cell of the grid or one row of the list. Cells are recycled
// by the virtualised views, so everything shown is (re)derived in setURI and
// setVisual.
type fileItem struct {
	widget.BaseWidget
	picker FilePicker
	zoom   func() float32
	itemSz func(view ViewLayout, zoom float32) fyne.Size
	id     int
	uri    fyne.URI

	// lookup returns the cached metadata for a URI (fileList.entry); entry is
	// the one currently shown. Items built outside a fileList have no lookup.
	lookup func(fyne.URI) *fileEntry
	entry  *fileEntry

	// icon draws file icons with an extension badge (grid view);
	// customIcon draws everything else: accent folders, folder art and the
	// list view's kind glyphs. emblem marks special folders (Music, ...).
	icon       *widget.FileIcon
	customIcon *widget.Icon
	emblem     *widget.Icon
	// iconVariant is the theme variant the kind colours were picked for.
	iconVariant fyne.ThemeVariant
	thumbnail   *canvas.Image
	thumbFrame  *canvas.Rectangle
	label       *widget.Label
	// labelBox holds label under readableTheme, so the name of an unusable
	// entry (LowImportance) is muted but stays readable.
	labelBox *container.ThemeOverride
	// meta holds the list view's Modified, Size and Kind columns.
	meta [3]*canvas.Text

	bg        *canvas.Rectangle // selection
	focusRing *canvas.Rectangle // keyboard focus
	check     *canvas.Circle    // multi-select badge (grid)
	checkMark *widget.Icon

	visual itemVisual
	look   entryLook

	gridTruncWidth  float32
	gridTextSize    float32
	gridLabelQueued bool

	currentPath string
	currentView ViewLayout
	currentZoom float32

	// Thumbnail request state. thumbSeq increases whenever the cell starts
	// showing something else, so late timers and results are ignored.
	thumbSeq    uint64
	thumbTimer  *time.Timer
	thumbCancel func()
	// thumbPx is the pixel size of the generated thumbnail on show, or zero
	// when none is shown (folder art fills the icon square instead).
	thumbPx fyne.Size

	// onDestroy runs when refyne drops the cell's renderer (the owning
	// fileList stops tracking it).
	onDestroy func()

	// clicks is the double-click tracker shared by the owning fileList; when
	// nil (an item built outside a fileList) the item lazily keeps its own.
	clicks *clickTracker
}

// itemVisual is the state of a cell that changes while its item does not:
// selection, the keyboard focus ring and the multi-select check badge.
type itemVisual struct {
	selected bool
	// joinAbove and joinBelow are set in the list view when the neighbouring
	// rows are selected too, so a contiguous selection reads as one block.
	joinAbove, joinBelow bool
	focused              bool
	checked              bool
}

// clickTracker recognises double-clicks in the virtualised list and grid.
// Cells are recycled for other files while scrolling or after a folder change,
// so a per-cell timestamp could pair a click on one file with a click on a
// different file that happened to land in the same cell. Keying on the URI
// makes a double-click mean "the same file, twice, in quick succession".
type clickTracker struct {
	uri string
	at  time.Time
}

// register records a plain primary click on uri at now and reports whether it
// completes a double-click. A completed double-click resets the tracker so a
// third click starts a new pair instead of activating again.
func (c *clickTracker) register(uri string, now time.Time, delay time.Duration) bool {
	if uri != "" && uri == c.uri && now.Sub(c.at) < delay {
		c.reset()
		return true
	}
	c.uri, c.at = uri, now
	return false
}

func (c *clickTracker) reset() {
	*c = clickTracker{}
}

func newFileItem(p FilePicker, zoom func() float32, itemSize func(view ViewLayout, zoom float32) fyne.Size) *fileItem {
	item := &fileItem{
		picker:     p,
		zoom:       zoom,
		itemSz:     itemSize,
		icon:       widget.NewFileIcon(nil),
		customIcon: widget.NewIcon(nil),
		emblem:     widget.NewIcon(nil),
		thumbnail:  canvas.NewImageFromImage(nil),
		thumbFrame: canvas.NewRectangle(nil),
		label:      widget.NewLabel(""),
		bg:         canvas.NewRectangle(theme.Color(theme.ColorNameSelection)),
		focusRing:  canvas.NewRectangle(nil),
		check:      canvas.NewCircle(theme.Color(theme.ColorNamePrimary)),
		checkMark:  widget.NewIcon(theme.NewColoredResource(theme.ConfirmIcon(), theme.ColorNameForegroundOnPrimary)),
	}
	for i := range item.meta {
		item.meta[i] = canvas.NewText("", mutedText())
		item.meta[i].Hide()
	}
	item.meta[1].Alignment = fyne.TextAlignTrailing // sizes line up on the right
	item.thumbnail.FillMode = canvas.ImageFillContain
	item.thumbFrame.StrokeWidth = 1
	item.focusRing.StrokeWidth = 2
	for _, o := range []fyne.CanvasObject{item.thumbnail, item.thumbFrame, item.customIcon, item.emblem, item.bg, item.focusRing, item.check, item.checkMark} {
		o.Hide()
	}
	item.label.Truncation = fyne.TextTruncateEllipsis
	item.labelBox = container.NewThemeOverride(item.label, readableTheme{})
	item.ExtendBaseWidget(item)
	return item
}

func (i *fileItem) CreateRenderer() fyne.WidgetRenderer {
	i.applyColors()
	return &fileItemRenderer{item: i}
}

func (i *fileItem) zoomScale() float32 {
	if i.zoom == nil {
		return 1.0
	}
	z := i.zoom()
	if z <= 0 {
		return 1.0
	}
	return z
}

func (i *fileItem) setURI(u fyne.URI, view ViewLayout) {
	zoom := i.zoomScale()
	path := u.Path()
	var e *fileEntry
	if i.lookup != nil {
		e = i.lookup(u)
	}

	// Fast path: avoid re-doing expensive work (icon/thumbnail resets, timers) during resize/layout churn.
	// Grid/list virtualization can call UpdateItem repeatedly even when the underlying URI hasn't changed.
	// A reload brings new entries, so the entry must match too.
	if i.currentPath == path && i.currentView == view && i.currentZoom == zoom && (e == nil || e == i.entry) {
		i.uri = u
		// A folder that failed to open is marked unreadable after it was shown.
		if i.entry != nil && i.entry.look() != i.look {
			if !i.thumbnail.Visible() {
				i.showIcon()
			}
			i.applyLook()
		}
		return
	}
	if e == nil {
		e = entryFromURI(u)
	}

	i.uri = u
	i.entry = e
	// The icon comes from the cached entry: a plain URI would make FileIcon
	// stat, open and sniff the file on every refresh.
	i.icon.SetURI(entryIconURI{URI: u, entry: e})
	name := e.name

	i.currentPath = path
	i.currentView = view
	i.currentZoom = zoom

	if view == GridView {
		i.label.Alignment = fyne.TextAlignCenter
		// We manually wrap with '\n' so we can keep file extensions intact.
		i.label.Wrapping = fyne.TextWrapOff
		i.label.Truncation = fyne.TextTruncateClip

		// Keep formatting stable while GridWrap stretches cells during resize.
		truncWidth := i.gridBaseWidthForZoom(zoom)
		name = formatGridName(name, e.isDir, truncWidth, i.label.TextStyle)
		i.gridTruncWidth = truncWidth
		i.gridTextSize = theme.TextSize()
	} else {
		i.label.Alignment = fyne.TextAlignLeading
		i.label.Wrapping = fyne.TextWrapOff
		i.label.Truncation = fyne.TextTruncateEllipsis
	}
	i.look = e.look()
	i.label.Importance = i.labelImportance()
	i.label.SetText(name)
	i.setMeta(view, e)

	// Thumbnail handling
	i.stopThumbnail()
	i.thumbnail.Hide()
	i.thumbFrame.Hide()
	i.thumbnail.Image = nil
	i.thumbnail.File = ""
	i.thumbnail.Resource = nil
	i.thumbnail.FillMode = canvas.ImageFillContain
	i.thumbnail.CornerRadius = 0
	i.thumbPx = fyne.Size{}
	i.showIcon()

	// A .background image found by the listing replaces the folder icon.
	if details := e.fancy; details != nil && details.BackgroundURI != nil {
		// We can treat this like a pre-existing thumbnail. Size it
		// before refreshing: file-backed images skip rendering at 0x0.
		i.thumbnail.File = details.BackgroundURI.Path()
		i.thumbnail.FillMode = details.BackgroundFill
		i.thumbnail.Translucency = i.look.translucency()
		i.placeThumbnail()
		i.thumbnail.Refresh()
		i.hideIcons()
		i.thumbnail.Show()
		return
	}

	if view == GridView && !e.isDir {
		i.requestThumbnail(u, e)
	}
}

// entryLook is how subdued an entry is drawn.
type entryLook int

const (
	lookNormal entryLook = iota
	// lookHidden subdues the icon of a hidden item; its name stays readable.
	lookHidden
	// lookUnusable subdues the whole item: a folder that could not be opened
	// or a link to nothing.
	lookUnusable
)

func (e *fileEntry) look() entryLook {
	switch {
	case e.unreadable || e.brokenLink:
		return lookUnusable
	case e.hidden:
		return lookHidden
	}
	return lookNormal
}

func (l entryLook) translucency() float64 {
	if l == lookNormal {
		return 0
	}
	return 0.5
}

func (i *fileItem) labelImportance() widget.Importance {
	if i.look == lookUnusable {
		return widget.LowImportance
	}
	return widget.MediumImportance
}

// showIcon shows the entry's icon (until a thumbnail replaces it). Folders are
// accent coloured, with an emblem for the special folders in home. Files are
// coloured by kind (see kindIcon): FileIcon with its extension badge in the
// grid, the plain glyph in the list. Hidden entries get grey icons and
// unusable ones disabled icons.
func (i *fileItem) showIcon() {
	e := i.entry
	if e == nil {
		return
	}
	i.look = e.look()
	subdued := i.look != lookNormal
	tint := func(res fyne.Resource, color fyne.ThemeColorName) fyne.Resource {
		switch i.look {
		case lookUnusable:
			return theme.NewDisabledResource(res)
		case lookHidden:
			color = theme.ColorNamePlaceHolder
		}
		return theme.NewColoredResource(res, color)
	}

	var res, emblem fyne.Resource
	switch {
	case e.isDir:
		res = tint(theme.FolderIcon(), theme.ColorNamePrimary)
		if e.fancy != nil && e.fancy.BackgroundResource != nil {
			emblem = theme.NewColoredResource(e.fancy.BackgroundResource, theme.ColorNameForegroundOnPrimary)
		}
	case subdued:
		res = tint(e.iconResource(), theme.ColorNamePlaceHolder)
	case e.isPackage:
		// One item, like an app in Finder: no extension badge, which would
		// only show a clipped ".phot" for a Photos library.
		res = tint(theme.FileApplicationIcon(), theme.ColorNameForeground)
	case i.currentView != GridView:
		res = kindIcon(e)
	}
	i.iconVariant = currentVariant()

	if res == nil {
		i.icon.Show()
		i.customIcon.Hide()
	} else {
		i.customIcon.SetResource(res)
		i.customIcon.Show()
		i.icon.Hide()
	}
	if emblem == nil {
		i.emblem.Hide()
	} else {
		i.emblem.SetResource(emblem)
		i.emblem.Show()
	}
}

func (i *fileItem) hideIcons() {
	i.icon.Hide()
	i.customIcon.Hide()
	i.emblem.Hide()
}

// applyLook re-applies the item's look after its entry changed state.
func (i *fileItem) applyLook() {
	i.look = i.entry.look()
	i.label.Importance = i.labelImportance()
	i.label.Refresh()
	i.thumbnail.Translucency = i.look.translucency()
	i.applyColors()
	for _, t := range i.meta {
		t.Refresh()
	}
}

// setMeta fills the list view's columns. Their widths only depend on the text
// size, so the values are shortened here rather than on every layout.
func (i *fileItem) setMeta(view ViewLayout, e *fileEntry) {
	if view == GridView {
		for _, t := range i.meta {
			t.Text = ""
		}
		return
	}
	m := listMetrics()
	for n, v := range []struct {
		text  string
		width float32
	}{
		{modifiedFor(e, time.Now()), m.mod},
		{sizeFor(e), m.size},
		{kindFor(e), m.kind},
	} {
		t := i.meta[n]
		t.TextSize = theme.TextSize()
		t.Text = ellipsize(v.text, v.width, t.TextSize)
		t.Refresh()
	}
}

// ellipsize shortens s with a trailing "…" so it is no wider than width.
func ellipsize(s string, width, textSize float32) string {
	return ellipsizeStyled(s, width, textSize, fyne.TextStyle{})
}

// ellipsizeStyled is ellipsize for text drawn in style.
func ellipsizeStyled(s string, width, textSize float32, style fyne.TextStyle) string {
	measure := func(s string) float32 {
		return fyne.MeasureText(s, textSize, style).Width
	}
	if measure(s) <= width {
		return s
	}
	// "Shared …" reads as a gap: the ellipsis follows the last character.
	prefix := strings.TrimRightFunc(fitPrefixByWidth(s, width-measure(ellipsis), measure), unicode.IsSpace)
	return prefix + ellipsis
}

// thumbnailSettleDelay is how long a cell must keep showing the same file
// before its thumbnail is requested, so fast scrolling does not queue work
// for cells that are gone a moment later. Memory hits skip the wait.
const thumbnailSettleDelay = 120 * time.Millisecond

// requestThumbnail shows u's thumbnail at once when it is in the memory
// cache, and otherwise requests it after the settle delay. The request is
// cancelled if the cell moves on to another file first (stopThumbnail).
func (i *fileItem) requestThumbnail(u fyne.URI, e *fileEntry) {
	path, ok := supportedThumbnailPath(u)
	if !ok {
		return
	}
	// The listing's metadata identifies the file version, so a cached
	// thumbnail of an older version is not shown.
	var want thumbStamp
	if e.hasInfo {
		want = thumbStamp{path: path, size: e.size, mod: e.modTime.UnixNano()}
	}
	m := GetThumbnailManager()
	if img := m.memory.lookup(path, want); img != nil {
		i.showThumbnail(img)
		return
	}

	seq := i.thumbSeq
	i.thumbTimer = time.AfterFunc(thumbnailSettleDelay, func() {
		fyne.Do(func() {
			if i.thumbSeq != seq {
				return
			}
			i.thumbTimer = nil
			i.thumbCancel = m.request(path, want, func(img image.Image, _ bool) {
				fyne.Do(func() {
					if i.thumbSeq == seq {
						i.showThumbnail(img)
					}
				})
			})
		})
	})
}

// stopThumbnail abandons the pending thumbnail of the file the cell showed.
func (i *fileItem) stopThumbnail() {
	i.thumbSeq++
	if i.thumbTimer != nil {
		i.thumbTimer.Stop()
		i.thumbTimer = nil
	}
	if i.thumbCancel != nil {
		i.thumbCancel()
		i.thumbCancel = nil
	}
}

// showThumbnail swaps the icon for img, with rounded corners and a hairline
// frame so light pictures keep an edge on a light background. Thumbnails
// usually arrive after the cell was laid out, and Refresh does not re-run
// Layout, so the image is placed here; otherwise it would stay at 0x0.
func (i *fileItem) showThumbnail(img image.Image) {
	b := img.Bounds()
	if b.Empty() {
		return
	}

	i.thumbnail.File = ""
	i.thumbnail.Resource = nil
	i.thumbnail.FillMode = canvas.ImageFillContain
	i.thumbnail.Image = img
	i.thumbnail.Translucency = i.look.translucency()
	i.thumbPx = fyne.NewSize(float32(b.Dx()), float32(b.Dy()))
	i.applyColors()
	i.placeThumbnail()
	i.thumbnail.Refresh()
	i.hideIcons()
	i.thumbnail.Show()
	// Transparent pictures (logos, icons) have no edge to frame.
	if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
		i.thumbFrame.Show()
	} else {
		i.thumbFrame.Hide()
	}
	i.Refresh()
}

// placeThumbnail moves the thumbnail (and its frame) into place for the
// item's current size. Before the first layout the size is zero and Layout
// places it instead.
func (i *fileItem) placeThumbnail() {
	size := i.Size()
	if size.IsZero() {
		return
	}
	pos, sz := thumbnailRect(size, i.currentView, i.zoomScale(), i.thumbPx)
	for _, o := range []fyne.CanvasObject{i.thumbnail, i.thumbFrame} {
		o.Move(pos)
		o.Resize(sz)
	}
}

// thumbnailRect is where a thumbnail of px pixels sits in a cell: the icon
// square shrunk to the image's own shape, so rounded corners (and any frame)
// follow the picture rather than an invisible letterbox. Images smaller than
// the square keep their size (one pixel per point) instead of being blown up
// into a blur. The rect is centred horizontally and rests on the bottom of
// the square, so every thumbnail in a grid row sits on the same line just
// above its name. A zero px means "fill the icon square" (folder art).
func thumbnailRect(size fyne.Size, view ViewLayout, zoom float32, px fyne.Size) (fyne.Position, fyne.Size) {
	pos, box := iconRect(size, view, zoom)
	if px.Width <= 0 || px.Height <= 0 {
		return pos, box
	}
	scale := min(box.Width/px.Width, box.Height/px.Height, 1)
	fit := fyne.NewSize(px.Width*scale, px.Height*scale)
	return fyne.NewPos(pos.X+(box.Width-fit.Width)/2, pos.Y+box.Height-fit.Height), fit
}

// iconRect returns where the icon, custom folder art and thumbnail sit inside
// a cell of the given size: a square centred horizontally at the top of a grid
// cell, or at the leading edge and vertically centred in a list row. A late
// thumbnail lands where the icon was, fitted inside it (thumbnailRect).
func iconRect(size fyne.Size, view ViewLayout, zoom float32) (fyne.Position, fyne.Size) {
	pad := theme.Padding()
	if view == GridView {
		side := float32(fileIconSize) * zoom
		return fyne.NewPos((size.Width-side)/2, pad), fyne.NewSquareSize(side)
	}
	side := float32(fileInlineIconSize) * zoom
	return fyne.NewPos(pad, (size.Height-side)/2), fyne.NewSquareSize(side)
}

// emblemRect places a special folder's emblem on the body of the folder icon
// drawn in the icon rect (below the tab, slightly right of centre).
func emblemRect(iconPos fyne.Position, iconSize fyne.Size) (fyne.Position, fyne.Size) {
	side := iconSize.Width * 0.4
	return fyne.NewPos(iconPos.X+(iconSize.Width-side)/2, iconPos.Y+iconSize.Height*0.56-side/2), fyne.NewSquareSize(side)
}

// setVisual applies v, repainting only the decorations that depend on it and
// only when something changed. Recycled cells always get a fresh state from
// UpdateItem, so this is safe to skip when equal.
func (i *fileItem) setVisual(v itemVisual) {
	if v == i.visual {
		return
	}
	i.visual = v
	show := func(o fyne.CanvasObject, on bool) {
		if on {
			o.Show()
		} else {
			o.Hide()
		}
	}
	show(i.bg, v.selected)
	show(i.focusRing, v.focused)
	show(i.check, v.checked)
	show(i.checkMark, v.checked)
	i.layoutDecorations(i.Size())
	i.bg.Refresh()
	i.focusRing.Refresh()
}

// layoutDecorations sizes the selection, focus ring and check badge. The
// selection and ring cover the whole cell with the same rounded corners as the
// views' own hover highlight underneath, so the indicators never look nested.
// In the list a selected row joined to a selected neighbour reaches into the
// row gap and squares off that side, so a run of rows reads as one block.
func (i *fileItem) layoutDecorations(size fyne.Size) {
	if size.IsZero() {
		return
	}
	r := theme.SelectionRadiusSize()
	pos, bgSize := fyne.NewPos(0, 0), size
	top, bottom := r, r
	if i.currentView != GridView {
		half := theme.Padding() / 2
		if i.visual.joinAbove {
			pos.Y -= half
			bgSize.Height += half
			top = 0
		}
		if i.visual.joinBelow {
			bgSize.Height += half
			bottom = 0
		}
	}
	// CornerRadius is the fallback for a zero per-corner radius, so it must
	// be zero for a squared corner to stay square.
	i.bg.CornerRadius = 0
	i.bg.TopLeftCornerRadius, i.bg.TopRightCornerRadius = top, top
	i.bg.BottomLeftCornerRadius, i.bg.BottomRightCornerRadius = bottom, bottom
	i.bg.Move(pos)
	i.bg.Resize(bgSize)

	// Inset by half the stroke so the views' clipping never cuts an edge.
	inset := i.focusRing.StrokeWidth / 2
	i.focusRing.CornerRadius = r
	i.focusRing.Move(fyne.NewPos(inset, inset))
	i.focusRing.Resize(size.SubtractWidthHeight(inset*2, inset*2))

	// The check badge sits in the cell's top-leading corner, clear of the icon.
	side := max(14, 18*i.zoomScale())
	corner := theme.Padding() * 1.5
	i.check.Move(fyne.NewPos(corner, corner))
	i.check.Resize(fyne.NewSquareSize(side))
	markInset := side * 0.18
	i.checkMark.Move(fyne.NewPos(corner+markInset, corner+markInset))
	i.checkMark.Resize(fyne.NewSquareSize(side - markInset*2))
}

// applyColors re-reads every theme colour the item paints itself, so a light
// or dark switch recolours it.
func (i *fileItem) applyColors() {
	// The kind colours are not theme colours: pick them again for the new
	// variant (the grid's FileIcon asks its URI again when refreshed).
	if i.entry != nil && i.iconVariant != currentVariant() && !i.thumbnail.Visible() {
		i.showIcon()
	}
	i.bg.FillColor = theme.Color(theme.ColorNameSelection)
	i.focusRing.StrokeColor = theme.Color(theme.ColorNamePrimary)
	i.check.FillColor = theme.Color(theme.ColorNamePrimary)
	i.thumbFrame.StrokeColor = theme.Color(theme.ColorNameSeparator)
	i.thumbnail.CornerRadius = theme.InputRadiusSize()
	i.thumbFrame.CornerRadius = theme.InputRadiusSize()
	// Muted but readable, unusable entries included: their icon is what
	// greys out.
	metaColor := mutedText()
	for _, t := range i.meta {
		t.Color = metaColor
	}
}

// Tapped selects the item on mobile. Desktop clicks, including double-clicks,
// are handled in MouseUp: the driver always delivers MouseUp, whereas Tapped is
// skipped when the pointer wobbled enough to start a drag.
func (i *fileItem) Tapped(*fyne.PointEvent) {
	if fyne.CurrentDevice().IsMobile() {
		i.picker.Select(i.id)
	}
}

func (i *fileItem) clickTracker() *clickTracker {
	if i.clicks == nil {
		i.clicks = &clickTracker{}
	}
	return i.clicks
}

// entryNavigator is implemented by pickers that can open a folder entry
// asynchronously (the dialog), reporting failures instead of opening it.
type entryNavigator interface {
	navigateToEntry(e *fileEntry)
}

// activate opens the item as a double-click does: folders (and symlinks to
// folders) are entered, anything else is selected and confirmed. A folder is
// never handed to OpenSelection, even when it cannot be read.
func (i *fileItem) activate() {
	e := i.entry
	if e == nil {
		e = entryFromURI(i.uri)
	}
	if e.isDir {
		if n, ok := i.picker.(entryNavigator); ok {
			n.navigateToEntry(e)
		} else if l, err := fsLister(i.uri); err == nil {
			i.picker.SetLocation(l)
		}
		return
	}
	i.picker.Select(i.id)
	i.picker.OpenSelection()
}

var (
	_ desktop.Mouseable      = (*fileItem)(nil)
	_ fyne.SecondaryTappable = (*fileItem)(nil)
)

func (i *fileItem) MouseDown(e *desktop.MouseEvent) {
	i.picker.DismissMenu()
}

// TappedSecondary opens the item's context menu (a right-click, or a long
// press on mobile), in every mode. The item becomes the menu's subject
// first; see fileDialog.selectForMenu.
func (i *fileItem) TappedSecondary(e *fyne.PointEvent) {
	if i.uri == nil {
		return
	}
	if fd, ok := i.picker.(*fileDialog); ok {
		fd.fileList.setFocusVisible(false)
		fd.selectForMenu(i.id)
	}
	i.showContextMenu(e.Position)
}

func (i *fileItem) MouseUp(e *desktop.MouseEvent) {
	if e.Button != desktop.MouseButtonPrimary {
		return // right-clicks arrive as TappedSecondary
	}
	i.click(e.Modifier)
}

// click is a primary click on the item with the mouse modifiers mods (as
// the driver reports them on mouse events; see mouseModifiers).
func (i *fileItem) click(mods fyne.KeyModifier) {
	fd, isDialog := i.picker.(*fileDialog)
	if isDialog {
		// Guard against accidental clicks after drag
		if fd.fileList.dragSelecting || time.Since(fd.fileList.lastDragTime) < 200*time.Millisecond {
			return
		}
		// Pointer use hides the keyboard focus ring until a key is pressed.
		fd.fileList.setFocusVisible(false)
	}

	switch {
	// Ctrl-click toggles. On macOS the driver delivers Control-click as a
	// secondary click and reports Cmd as Control on mouse events, so this
	// is Cmd-click there.
	case mods&fyne.KeyModifierControl != 0:
		i.clickTracker().reset()
		i.picker.ToggleSelection(i.id)
	case mods&fyne.KeyModifierShift != 0:
		i.clickTracker().reset()
		i.picker.ExtendSelection(i.id)
	default:
		if i.uri != nil && i.clickTracker().register(i.uri.String(), time.Now(), fyne.CurrentApp().Driver().DoubleTapDelay()) {
			// The first click already selected the item and focused the view.
			i.activate()
			return
		}
		i.picker.Select(i.id)
	}

	// Hand keyboard focus to the file list so the user can keep navigating with
	// the arrow keys (and confirm with Return) without first pressing Tab.
	if isDialog {
		fd.focusFileList(i.id)
	}
}

// showContextMenu opens the item's menu at pos. The dialog builds the full
// menu (itemMenuHost); other pickers get selection and Copy Path.
func (i *fileItem) showContextMenu(pos fyne.Position) {
	if i.uri == nil {
		return
	}
	if host, ok := i.picker.(itemMenuHost); ok {
		e := i.entry
		if e == nil {
			e = entryFromURI(i.uri)
		}
		i.picker.ShowMenu(host.itemMenu(e), pos, i)
		return
	}

	var items []*fyne.MenuItem
	if i.picker.IsMultiSelect() {
		label := lang.L("Select")
		if i.picker.IsSelected(i.uri) {
			label = lang.L("Deselect")
		}
		items = append(items, fyne.NewMenuItem(label, func() { i.picker.ToggleSelection(i.id) }))
	}
	items = append(items, fyne.NewMenuItem(lang.L("Copy Path"), func() { i.picker.CopyPath(i.uri) }))
	i.picker.ShowMenu(fyne.NewMenu("", items...), pos, i)
}

func (i *fileItem) ensureGridLabel(width float32) {
	if i.currentView != GridView || i.entry == nil || i.entry.name == "" || width <= 0 {
		return
	}

	targetWidth := i.gridTruncationWidth(width)

	// Avoid churn during continuous resize.
	if abs32(targetWidth-i.gridTruncWidth) < 1.0 && i.gridTextSize == theme.TextSize() {
		return
	}

	// Defer updates from layout callbacks to avoid re-entrant layout panics.
	if i.gridLabelQueued {
		return
	}
	i.gridLabelQueued = true
	fyne.Do(func() {
		defer func() { i.gridLabelQueued = false }()

		if i.currentView != GridView || i.entry == nil || i.entry.name == "" {
			return
		}
		curWidth := i.labelBox.Size().Width
		if curWidth <= 0 {
			return
		}
		curTextSize := theme.TextSize()
		targetWidth := i.gridTruncationWidth(curWidth)
		if abs32(targetWidth-i.gridTruncWidth) < 1.0 && i.gridTextSize == curTextSize {
			return
		}

		newText := formatGridName(i.entry.name, i.entry.isDir, targetWidth, i.label.TextStyle)
		i.gridTruncWidth = targetWidth
		i.gridTextSize = curTextSize
		if i.label.Text != newText {
			i.label.SetText(newText)
		}
	})
}

func (i *fileItem) gridBaseWidthForZoom(zoom float32) float32 {
	baseWidth := float32(fileIconCellWidth) * zoom
	if i.itemSz != nil {
		if s := i.itemSz(GridView, zoom); s.Width > 0 {
			baseWidth = s.Width
		}
	}
	return baseWidth
}

func (i *fileItem) gridBaseWidth() float32 {
	return i.gridBaseWidthForZoom(i.zoomScale())
}

func (i *fileItem) gridTruncationWidth(actualWidth float32) float32 {
	return stableGridLabelWidth(i.gridBaseWidth(), actualWidth)
}

type fileItemRenderer struct {
	item *fileItem
}

func (r *fileItemRenderer) Layout(size fyne.Size) {
	i := r.item
	view := i.picker.GetView()
	zoom := i.zoomScale()

	i.layoutDecorations(size)

	// Place all image slots on every pass, visible or not, so whichever is
	// shown later (e.g. an async thumbnail) is already in position.
	iconPos, iconSize := iconRect(size, view, zoom)
	for _, o := range []fyne.CanvasObject{i.icon, i.customIcon} {
		o.Resize(iconSize)
		o.Move(iconPos)
	}
	emblemPos, emblemSize := emblemRect(iconPos, iconSize)
	i.emblem.Move(emblemPos)
	i.emblem.Resize(emblemSize)
	thumbPos, thumbSize := thumbnailRect(size, view, zoom, i.thumbPx)
	for _, o := range []fyne.CanvasObject{i.thumbnail, i.thumbFrame} {
		o.Resize(thumbSize)
		o.Move(thumbPos)
	}

	if view == GridView {
		// Size the label using the available height so the last line (extension)
		// never gets clipped due to rounding/padding differences.
		labelY := iconPos.Y + iconSize.Height + theme.Padding()
		labelH := max(size.Height-labelY-theme.Padding(), 0)
		i.labelBox.Resize(fyne.NewSize(size.Width, labelH))
		i.labelBox.Move(fyne.NewPos(0, labelY))
		for _, t := range i.meta {
			t.Hide()
		}

		// Recompute label text for the current width. This is important when the grid
		// flexes item widths during resize (e.g. when a column is added/removed), so
		// we don't end up with wrapped/clipped extensions.
		i.ensureGridLabel(size.Width)
		return
	}

	// List row: the name fills its column, the other columns follow. Text is
	// centred on the row like the icon; the label's MinSize includes its inner
	// padding, so it is taller than one line and may overhang the row.
	cols := listColumns(size.Width)
	labelH := i.label.MinSize().Height
	labelX := iconPos.X + iconSize.Width + theme.Padding()
	// The label insets its text, so its box may reach into the column gap
	// while the text stops at the column edge.
	labelW := max(cols.nameW-labelX+theme.InnerPadding(), 0)
	i.labelBox.Resize(fyne.NewSize(labelW, labelH))
	i.labelBox.Move(fyne.NewPos(labelX, (size.Height-labelH)/2))

	lineH := textLineHeight()
	y := (size.Height - lineH) / 2
	for n, col := range []struct {
		show bool
		x, w float32
	}{
		{cols.showMod, cols.modX, cols.modW},
		{cols.showSize, cols.sizeX, cols.sizeW},
		{cols.showKind, cols.kindX, cols.kindW},
	} {
		t := i.meta[n]
		if !col.show {
			t.Hide()
			continue
		}
		t.Move(fyne.NewPos(col.x, y))
		t.Resize(fyne.NewSize(col.w, lineH))
		t.Show()
	}
}

func (r *fileItemRenderer) MinSize() fyne.Size {
	view := r.item.picker.GetView()
	zoom := r.item.zoomScale()
	// Return stable base size. refyne's GridWrap.StretchItems handles stretching
	// at layout time to avoid feedback loops.
	return calculateItemSizeWithZoom(view, zoom)
}

// Refresh repaints the item. The thumbnail is deliberately not refreshed here:
// canvas.Image.Refresh re-reads file-backed images, and this runs on theme
// changes and thumbnail arrival; showThumbnail and setURI refresh it when it
// changes. Selection changes go through setVisual, not here.
func (r *fileItemRenderer) Refresh() {
	i := r.item
	i.applyColors()
	for _, o := range []fyne.CanvasObject{i.bg, i.focusRing, i.check, i.checkMark, i.thumbFrame, i.icon, i.customIcon, i.emblem, i.label} {
		o.Refresh()
	}
	for _, t := range i.meta {
		t.Refresh()
	}
}

func (r *fileItemRenderer) Objects() []fyne.CanvasObject {
	i := r.item
	return []fyne.CanvasObject{
		i.bg, i.icon, i.customIcon, i.emblem, i.thumbnail, i.thumbFrame, i.labelBox,
		i.meta[0], i.meta[1], i.meta[2], i.focusRing, i.check, i.checkMark,
	}
}

func (r *fileItemRenderer) Destroy() {
	r.item.stopThumbnail()
	if r.item.onDestroy != nil {
		r.item.onDestroy()
	}
}

// gridNameLines is how many lines a grid cell gives its name.
const gridNameLines = 2

func calculateItemSizeWithZoom(view ViewLayout, zoom float32) fyne.Size {
	pad := theme.Padding()
	if view == GridView {
		iconSize := float32(fileIconSize) * zoom
		cellWidth := float32(fileIconCellWidth) * zoom
		// Icon, then a label tall enough for the wrapped name (its MinSize
		// includes the label's inner padding), each with padding around it.
		return fyne.NewSize(cellWidth, pad+iconSize+pad+gridLabelHeight()+pad)
	}

	// List rows fit the icon or one line of text, whichever is taller, with
	// padding above and below so a selection never touches the text.
	iconSize := float32(fileInlineIconSize) * zoom
	return fyne.NewSize(0, max(iconSize, textLineHeight())+pad*2)
}

// textLineHeight is the height of one line of body text.
func textLineHeight() float32 {
	s, _ := fyne.CurrentApp().Driver().RenderedTextSize("Ag", theme.TextSize(), fyne.TextStyle{}, nil)
	return s.Height
}

// gridLabelHeight is the MinSize height of a label showing gridNameLines
// lines of body text: the lines plus the label's inner padding.
func gridLabelHeight() float32 {
	return textLineHeight()*gridNameLines + theme.InnerPadding()*2
}
