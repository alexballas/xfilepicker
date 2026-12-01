package dialog

import (
	"fmt"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// columnLayout positions the details-view columns inside a list row, in row
// coordinates. The Name column flexes; the others have fixed widths and are
// dropped, Kind first, when the row gets too narrow for a readable name.
type columnLayout struct {
	nameW        float32
	modX, modW   float32
	sizeX, sizeW float32
	kindX, kindW float32

	showMod, showSize, showKind bool
}

// listColumns lays out the columns of a list row width wide. Rows and the
// header both call it, so they always line up.
func listColumns(width float32) columnLayout {
	m := listMetrics()
	c := columnLayout{modW: m.mod, sizeW: m.size, kindW: m.kind}

	right := width - m.margin
	// Keep a column only while the name keeps its minimum width; each column
	// shown costs its width plus a gap.
	used := m.nameMin
	if used += m.gap + c.modW; used <= right {
		c.showMod = true
		if used += m.gap + c.sizeW; used <= right {
			c.showSize = true
			if used += m.gap + c.kindW; used <= right {
				c.showKind = true
			}
		}
	}

	x := right
	if c.showKind {
		x -= c.kindW
		c.kindX = x
		x -= m.gap
	}
	if c.showSize {
		x -= c.sizeW
		c.sizeX = x
		x -= m.gap
	}
	if c.showMod {
		x -= c.modW
		c.modX = x
		x -= m.gap
	}
	c.nameW = max32(x, 0)
	return c
}

// columnMetrics are the theme-dependent sizes behind listColumns.
type columnMetrics struct {
	textSize float32 // the text size they were measured at

	mod, size, kind float32 // fixed column widths
	gap             float32 // space between columns
	margin          float32 // space after the last column, clear of the scroll bar
	nameMin         float32 // narrowest Name column before columns are dropped
}

// metricsCache holds the last measured metrics. It is only touched on the UI
// thread.
var metricsCache columnMetrics

// listMetrics measures the widest values each column normally shows (and its
// header title with a sort arrow), so English dates and sizes are never cut.
// Measurements are cached per text size.
func listMetrics() columnMetrics {
	ts := theme.TextSize()
	if metricsCache.textSize == ts {
		return metricsCache
	}
	widest := func(samples ...string) float32 {
		w := float32(0)
		for _, s := range samples {
			w = max32(w, fyne.MeasureText(s, ts, fyne.TextStyle{}).Width)
		}
		return w
	}
	// Room for a column title in the header: bold caption text plus an arrow.
	title := func(name string) float32 {
		return fyne.MeasureText(name, theme.CaptionTextSize(), headerTextStyle).Width + headerArrowSize() + theme.Padding()
	}
	metricsCache = columnMetrics{
		textSize: ts,
		mod: max32(title(lang.L("Modified")), widest("Wednesday 00:00", "Sep 30, 2026",
			fmt.Sprintf(lang.L("Yesterday %s"), "00:00"), fmt.Sprintf(lang.L("Today %s"), "00:00"))),
		size: max32(title(lang.L("Size")), widest("999.9 MB", "999 "+lang.L("bytes"))),
		kind: max32(title(lang.L("Kind")), widest(lang.L("PDF Document"), lang.L("Presentation"), lang.L("Spreadsheet"))),

		gap:     theme.InnerPadding() * 2,
		margin:  theme.Padding() * 3,
		nameMin: ts * 20,
	}
	return metricsCache
}

var headerTextStyle = fyne.TextStyle{Bold: true}

func headerArrowSize() float32 {
	return theme.CaptionTextSize() + 4
}

// defaultAscending is the direction a column sorts in when it is first
// chosen: names and kinds A to Z, dates newest first, sizes largest first.
func defaultAscending(field sortField) bool {
	return field == sortByName || field == sortByKind
}

// listHeader is the column header row above the details view. Each title
// sorts by its column: the active column shows an arrow and a second click
// flips the direction. It aligns with the rows through listColumns, so it is
// laid out with the same horizontal inset as the list (inset).
type listHeader struct {
	widget.BaseWidget

	sortOrder func() FileSortOrder
	onSort    func(field sortField, ascending bool)

	cells     [4]*headerCell // Name, Modified, Size, Kind
	separator *canvas.Rectangle
	inset     float32
}

func newListHeader(sortOrder func() FileSortOrder, onSort func(sortField, bool)) *listHeader {
	h := &listHeader{sortOrder: sortOrder, onSort: onSort, inset: theme.Padding()}
	h.cells = [4]*headerCell{
		newHeaderCell(h, sortByName, lang.L("Name"), false),
		newHeaderCell(h, sortByDate, lang.L("Modified"), false),
		newHeaderCell(h, sortBySize, lang.L("Size"), true),
		newHeaderCell(h, sortByKind, lang.L("Kind"), false),
	}
	h.separator = canvas.NewRectangle(theme.Color(theme.ColorNameSeparator))
	h.ExtendBaseWidget(h)
	return h
}

// sortBy handles a click on a column title.
func (h *listHeader) sortBy(field sortField) {
	if h.onSort == nil {
		return
	}
	asc := defaultAscending(field)
	if h.sortOrder != nil {
		if current := h.sortOrder(); current.field() == field {
			asc = !current.ascending()
		}
	}
	h.onSort(field, asc)
}

func (h *listHeader) CreateRenderer() fyne.WidgetRenderer {
	objects := []fyne.CanvasObject{h.separator}
	for _, c := range h.cells {
		objects = append(objects, c)
	}
	return &listHeaderRenderer{h: h, objects: objects}
}

type listHeaderRenderer struct {
	h       *listHeader
	objects []fyne.CanvasObject
}

func (r *listHeaderRenderer) MinSize() fyne.Size {
	return fyne.NewSize(0, r.h.cells[0].MinSize().Height+theme.SeparatorThicknessSize())
}

func (r *listHeaderRenderer) Layout(size fyne.Size) {
	h := r.h
	cols := listColumns(size.Width - h.inset*2)
	gap := listMetrics().gap
	cellH := size.Height - theme.SeparatorThicknessSize()

	// Each title sits where its column's values start (or, for Size, where
	// they end); the cell's hover area reaches half way into the gaps.
	place := func(c *headerCell, show bool, x, w, textInset float32) {
		if !show {
			c.Hide()
			return
		}
		c.Show()
		c.textInset = textInset
		c.Move(fyne.NewPos(h.inset+x, 0))
		c.Resize(fyne.NewSize(w, cellH))
	}
	// Name aligns with the item icons, which sit one padding into the row.
	place(h.cells[0], true, 0, cols.nameW+gap/2, theme.Padding())
	place(h.cells[1], cols.showMod, cols.modX-gap/2, cols.modW+gap, gap/2)
	place(h.cells[2], cols.showSize, cols.sizeX-gap/2, cols.sizeW+gap, gap/2)
	place(h.cells[3], cols.showKind, cols.kindX-gap/2, cols.kindW+gap, gap/2)

	h.separator.Move(fyne.NewPos(h.inset, cellH))
	h.separator.Resize(fyne.NewSize(size.Width-h.inset*2, theme.SeparatorThicknessSize()))
}

func (r *listHeaderRenderer) Refresh() {
	r.h.separator.FillColor = theme.Color(theme.ColorNameSeparator)
	r.h.separator.Refresh()
	for _, c := range r.h.cells {
		c.Refresh()
	}
}

func (r *listHeaderRenderer) Objects() []fyne.CanvasObject { return r.objects }
func (r *listHeaderRenderer) Destroy()                     {}

// headerCell is one clickable column title.
type headerCell struct {
	widget.BaseWidget

	header   *listHeader
	field    sortField
	title    string
	trailing bool // right-aligned, like the column's values

	// textInset is the distance from the cell edge to the title (the leading
	// edge, or the trailing one for right-aligned cells).
	textInset float32
	hovered   bool
}

func newHeaderCell(h *listHeader, field sortField, title string, trailing bool) *headerCell {
	c := &headerCell{header: h, field: field, title: title, trailing: trailing}
	c.ExtendBaseWidget(c)
	return c
}

// active reports whether the listing is sorted by this column, and in which
// direction.
func (c *headerCell) active() (on, ascending bool) {
	if c.header.sortOrder == nil {
		return false, false
	}
	order := c.header.sortOrder()
	return order.field() == c.field, order.ascending()
}

func (c *headerCell) Tapped(*fyne.PointEvent) { c.header.sortBy(c.field) }

func (c *headerCell) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (c *headerCell) MouseIn(*desktop.MouseEvent) {
	c.hovered = true
	c.Refresh()
}

func (c *headerCell) MouseMoved(*desktop.MouseEvent) {}

func (c *headerCell) MouseOut() {
	c.hovered = false
	c.Refresh()
}

var (
	_ fyne.Tappable      = (*headerCell)(nil)
	_ desktop.Hoverable  = (*headerCell)(nil)
	_ desktop.Cursorable = (*headerCell)(nil)
)

func (c *headerCell) CreateRenderer() fyne.WidgetRenderer {
	r := &headerCellRenderer{
		cell:  c,
		bg:    canvas.NewRectangle(theme.Color(theme.ColorNameHover)),
		text:  canvas.NewText(c.title, mutedText()),
		arrow: widget.NewIcon(nil),
	}
	r.text.TextStyle = headerTextStyle
	r.Refresh()
	return r
}

type headerCellRenderer struct {
	cell  *headerCell
	bg    *canvas.Rectangle
	text  *canvas.Text
	arrow *widget.Icon
}

func (r *headerCellRenderer) MinSize() fyne.Size {
	return fyne.NewSize(r.text.MinSize().Width, r.text.MinSize().Height+theme.InnerPadding()*1.5)
}

func (r *headerCellRenderer) Layout(size fyne.Size) {
	// The hover highlight leaves a little air above and below.
	inset := theme.Padding() / 2
	r.bg.Move(fyne.NewPos(0, inset))
	r.bg.Resize(fyne.NewSize(size.Width, size.Height-inset*2))

	textSize := r.text.MinSize()
	arrow := headerArrowSize()
	textY := (size.Height - textSize.Height) / 2
	arrowY := (size.Height - arrow) / 2
	inner := r.cell.textInset
	if r.cell.trailing {
		// Right-aligned title; the arrow goes before it so the title stays
		// flush with the numbers below.
		textX := size.Width - inner - textSize.Width
		r.text.Move(fyne.NewPos(textX, textY))
		r.arrow.Move(fyne.NewPos(textX-arrow, arrowY))
	} else {
		r.text.Move(fyne.NewPos(inner, textY))
		r.arrow.Move(fyne.NewPos(inner+textSize.Width, arrowY))
	}
	r.text.Resize(textSize)
	r.arrow.Resize(fyne.NewSquareSize(arrow))
}

func (r *headerCellRenderer) Refresh() {
	on, asc := r.cell.active()

	r.bg.FillColor = theme.Color(theme.ColorNameHover)
	r.bg.CornerRadius = theme.SelectionRadiusSize()
	r.bg.Hidden = !r.cell.hovered
	r.bg.Refresh()

	r.text.TextSize = theme.CaptionTextSize()
	r.text.Color = mutedText()
	if on {
		r.text.Color = theme.Color(theme.ColorNameForeground)
	}
	r.text.Refresh()

	switch {
	case !on:
		r.arrow.Hide()
	case asc:
		r.arrow.SetResource(theme.MenuDropUpIcon())
		r.arrow.Show()
	default:
		r.arrow.SetResource(theme.MenuDropDownIcon())
		r.arrow.Show()
	}
	r.Layout(r.cell.Size())
}

func (r *headerCellRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.text, r.arrow}
}

func (r *headerCellRenderer) Destroy() {}
