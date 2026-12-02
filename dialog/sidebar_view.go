package dialog

import (
	"image/color"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// sidebarList draws the sidebar: a scrolling column of section headers and
// location rows on a lightly tinted background. The row holding the current
// folder carries a rounded highlight and an accent-tinted icon.
//
// It takes the keyboard when tabbed to: Up/Down/Home/End move a cursor that
// skips the headers, Space or Return opens the location, typing searches,
// and the dialog's shortcuts and Escape chain keep working. Headers are
// plain text, so they can be neither hovered nor clicked.
type sidebarList struct {
	widget.BaseWidget

	keys       keyRouter
	tips       *tooltips
	onActivate func(id int, keyboard bool)
	onTapped   func() // a click on the empty space below the rows

	rows    []sidebarRow
	items   []fyne.CanvasObject // per row: *sidebarHeader or *sidebarItem
	active  int                 // row holding the current folder, or -1
	cursor  int                 // keyboard cursor, a navigable row or -1
	focused bool

	content *fyne.Container
	scroll  *container.Scroll
}

func newSidebarList(keys keyRouter, tips *tooltips, onActivate func(int, bool), onTapped func()) *sidebarList {
	l := &sidebarList{keys: keys, tips: tips, onActivate: onActivate, onTapped: onTapped, active: -1, cursor: -1}
	l.content = container.New(sidebarLayout{})
	l.scroll = container.NewVScroll(l.content)
	l.ExtendBaseWidget(l)
	return l
}

// setRows shows rows. The keyboard cursor stays on its location; the
// caller sets the active row.
func (l *sidebarList) setRows(rows []sidebarRow) {
	if sameSidebarRows(l.rows, rows) {
		return
	}
	var cursorAt fyne.URI
	if l.isNavigable(l.cursor) {
		cursorAt = l.rows[l.cursor].uri
	}
	if l.tips != nil {
		if _, ours := l.tips.anchor.(*sidebarItem); ours {
			l.tips.hide() // its row is about to be replaced
		}
	}
	l.rows = rows
	l.active, l.cursor = -1, -1
	l.items = make([]fyne.CanvasObject, len(rows))
	for i, r := range rows {
		if r.kind == rowHeader {
			l.items[i] = newSidebarHeader(r.title)
			continue
		}
		l.items[i] = newSidebarItem(l, i)
		if cursorAt != nil && r.uri.String() == cursorAt.String() {
			l.cursor = i
		}
	}
	l.content.Objects = l.items
	l.content.Refresh()
}

func sameSidebarRows(a, b []sidebarRow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.kind != y.kind || x.title != y.title || x.available != y.available ||
			(x.uri == nil) != (y.uri == nil) || x.uri != nil && x.uri.String() != y.uri.String() ||
			(x.icon == nil) != (y.icon == nil) || x.icon != nil && x.icon.Name() != y.icon.Name() {
			return false
		}
	}
	return true
}

func (l *sidebarList) isNavigable(id int) bool {
	return id >= 0 && id < len(l.rows) && l.rows[id].navigable()
}

// setActive moves the "you are here" highlight to row id (-1 for none),
// repainting only the two rows involved, and scrolls it into view. Unless
// the sidebar has the keyboard, its cursor is dropped, so the next Tab into
// the sidebar starts from the new mark rather than an old row.
func (l *sidebarList) setActive(id int) {
	if !l.isNavigable(id) {
		id = -1
	}
	if id == l.active {
		return
	}
	if !l.focused {
		l.cursor = -1
	}
	old := l.active
	l.active = id
	l.refreshRow(old)
	l.refreshRow(id)
	l.scrollToRow(id)
}

// setCursor moves the keyboard cursor to row id and scrolls it into view.
func (l *sidebarList) setCursor(id int) {
	if !l.isNavigable(id) || id == l.cursor {
		return
	}
	old := l.cursor
	l.cursor = id
	l.refreshRow(old)
	l.refreshRow(id)
	l.scrollToRow(id)
}

func (l *sidebarList) refreshRow(id int) {
	if id >= 0 && id < len(l.items) {
		l.items[id].Refresh()
	}
}

// moveCursor steps the cursor over the navigable rows, skipping headers.
// From no cursor, it starts at the active row.
func (l *sidebarList) moveCursor(step int) {
	from := l.cursorOrActive()
	if from < 0 {
		l.setCursor(l.firstNavigable(0, 1))
		return
	}
	if next := l.firstNavigable(from+step, step); next >= 0 {
		l.setCursor(next)
	}
}

// cursorOrActive is the cursor's row, or the active row when the cursor is
// not on a navigable one; -1 when neither is.
func (l *sidebarList) cursorOrActive() int {
	for _, id := range []int{l.cursor, l.active} {
		if l.isNavigable(id) {
			return id
		}
	}
	return -1
}

// firstNavigable is the first navigable row from id going in direction
// step, or -1.
func (l *sidebarList) firstNavigable(id, step int) int {
	for ; id >= 0 && id < len(l.rows); id += step {
		if l.rows[id].navigable() {
			return id
		}
	}
	return -1
}

// scrollToRow scrolls just enough to show row id whole.
func (l *sidebarList) scrollToRow(id int) {
	if id < 0 || id >= len(l.items) {
		return
	}
	o := l.items[id]
	top, bottom := o.Position().Y, o.Position().Y+o.Size().Height
	off, view := l.scroll.Offset.Y, l.scroll.Size().Height
	pad := theme.Padding()
	switch {
	case top < off:
		l.scroll.ScrollToOffset(fyne.NewPos(0, max(0, top-pad)))
	case bottom > off+view && view > 0:
		l.scroll.ScrollToOffset(fyne.NewPos(0, bottom-view+pad))
	}
}

// FocusGained puts the cursor on the current location, where keyboard users
// expect to start from.
func (l *sidebarList) FocusGained() {
	l.focused = true
	if l.cursor = l.cursorOrActive(); l.cursor < 0 {
		l.cursor = l.firstNavigable(0, 1)
	}
	l.refreshRow(l.cursor)
	l.scrollToRow(l.cursor)
}

func (l *sidebarList) FocusLost() {
	l.focused = false
	l.refreshRow(l.cursor)
}

// TypedKey moves the cursor and opens locations, and gives the dialog the
// rest: Escape peels a layer off the dialog (a search typed before clicking
// a place, then the dialog itself), F5 refreshes and Backspace goes up.
func (l *sidebarList) TypedKey(ev *fyne.KeyEvent) {
	switch ev.Name {
	case fyne.KeyUp:
		l.moveCursor(-1)
	case fyne.KeyDown:
		l.moveCursor(1)
	case fyne.KeyHome:
		l.setCursor(l.firstNavigable(0, 1))
	case fyne.KeyEnd:
		l.setCursor(l.firstNavigable(len(l.rows)-1, -1))
	case fyne.KeySpace, fyne.KeyReturn, fyne.KeyEnter:
		if l.isNavigable(l.cursor) {
			l.onActivate(l.cursor, true)
		}
	default:
		forwardKey(l.keys, ev)
	}
}

// TypedRune searches, as typing does in the file view. Space is skipped: it
// opens the row (see TypedKey), and must not also start a search.
func (l *sidebarList) TypedRune(r rune) {
	if r == ' ' {
		return
	}
	l.keys.appendRuneToSearch(r)
}

// TypedShortcut runs the dialog's shortcuts (Select All included). Anything
// else goes to the window canvas, as it would with nothing focused.
func (l *sidebarList) TypedShortcut(s fyne.Shortcut) {
	if forwardShortcut(l.keys, s) {
		return
	}
	if c, ok := fyne.CurrentApp().Driver().CanvasForObject(l).(fyne.Shortcutable); ok {
		c.TypedShortcut(s)
	}
}

// Tapped handles clicks on the empty space below the rows, which select
// nothing; the keyboard goes back to the file view.
func (l *sidebarList) Tapped(*fyne.PointEvent) {
	if l.onTapped != nil {
		l.onTapped()
	}
}

func (l *sidebarList) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(sidebarTint())
	return &sidebarListRenderer{list: l, bg: bg, objects: []fyne.CanvasObject{bg, l.scroll}}
}

var (
	_ fyne.Focusable    = (*sidebarList)(nil)
	_ fyne.Shortcutable = (*sidebarList)(nil)
	_ fyne.Tappable     = (*sidebarList)(nil)
)

// sidebarTint is the sidebar's background: a faint wash of the hover
// colour, which sets the pane apart from the listing in light and dark
// themes alike without a hard edge.
func sidebarTint() color.Color {
	c := color.NRGBAModel.Convert(theme.Color(theme.ColorNameHover)).(color.NRGBA)
	c.A = uint8(float32(c.A) * 0.6)
	return c
}

type sidebarListRenderer struct {
	list    *sidebarList
	bg      *canvas.Rectangle
	objects []fyne.CanvasObject
}

// Layout lets the tint bleed up and down to the header and footer rules
// (see bodyBleed), so the pane reads as one full-height column rather than
// an inset card. The tint is not interactive, so drawing beyond the widget
// is harmless.
func (r *sidebarListRenderer) Layout(size fyne.Size) {
	bleed := bodyBleed()
	r.bg.Move(fyne.NewPos(0, -bleed))
	r.bg.Resize(size.AddWidthHeight(0, bleed*2))
	r.list.scroll.Resize(size)
}

func (r *sidebarListRenderer) MinSize() fyne.Size { return r.list.scroll.MinSize() }

func (r *sidebarListRenderer) Refresh() {
	r.bg.FillColor = sidebarTint()
	r.bg.Refresh()
	r.list.content.Refresh()
}

func (r *sidebarListRenderer) Objects() []fyne.CanvasObject { return r.objects }
func (r *sidebarListRenderer) Destroy()                     {}

// sidebarMetrics is the sidebar's geometry at the current theme sizes.
type sidebarMetrics struct {
	inset   float32 // between the pane's edges and the rows
	top     float32 // above the first row
	rowH    float32
	gap     float32 // between rows
	headerH float32
	// sectionGap is the extra space above every header but the first.
	sectionGap float32
}

func currentSidebarMetrics() sidebarMetrics {
	pad, inner := theme.Padding(), theme.InnerPadding()
	return sidebarMetrics{
		inset:      pad * 1.5,
		top:        pad,
		rowH:       max(theme.IconInlineSize(), textLineHeight()) + inner*1.5,
		gap:        pad / 2,
		headerH:    sidebarHeaderTextSize().Height + inner,
		sectionGap: inner,
	}
}

// sidebarLayout stacks the headers and rows; it only moves and resizes them.
type sidebarLayout struct{}

func (sidebarLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	m := currentSidebarMetrics()
	w := size.Width - m.inset*2
	y := m.top
	for i, o := range objects {
		h, after := m.rowH, m.gap
		if _, header := o.(*sidebarHeader); header {
			if i > 0 {
				y += m.sectionGap
			}
			h, after = m.headerH, 0
		}
		o.Move(fyne.NewPos(m.inset, y))
		o.Resize(fyne.NewSize(w, h))
		y += h + after
	}
}

func (sidebarLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	m := currentSidebarMetrics()
	h := m.top * 2
	for i, o := range objects {
		if _, header := o.(*sidebarHeader); header {
			if i > 0 {
				h += m.sectionGap
			}
			h += m.headerH
			continue
		}
		h += m.rowH + m.gap
	}
	return fyne.NewSize(m.inset*2+theme.IconInlineSize(), h)
}

// sidebarHeader is a section title, in small capitals above its rows.
type sidebarHeader struct {
	widget.BaseWidget
	title string
}

func newSidebarHeader(title string) *sidebarHeader {
	h := &sidebarHeader{title: title}
	h.ExtendBaseWidget(h)
	return h
}

var sidebarHeaderStyle = fyne.TextStyle{Bold: true}

func sidebarHeaderTextSize() fyne.Size {
	s, _ := fyne.CurrentApp().Driver().RenderedTextSize("AG", theme.CaptionTextSize(), sidebarHeaderStyle, nil)
	return s
}

func (h *sidebarHeader) CreateRenderer() fyne.WidgetRenderer {
	text := canvas.NewText(strings.ToUpper(h.title), mutedText())
	text.TextStyle = sidebarHeaderStyle
	text.TextSize = theme.CaptionTextSize()
	return &sidebarHeaderRenderer{text: text}
}

type sidebarHeaderRenderer struct{ text *canvas.Text }

// Layout lines the title up with the row icons, sitting on the rows below.
func (r *sidebarHeaderRenderer) Layout(size fyne.Size) {
	ts := r.text.MinSize()
	r.text.Resize(ts)
	r.text.Move(fyne.NewPos(theme.InnerPadding(), size.Height-ts.Height-theme.Padding()/2))
}

func (r *sidebarHeaderRenderer) MinSize() fyne.Size { return r.text.MinSize() }

func (r *sidebarHeaderRenderer) Refresh() {
	r.text.Color = mutedText()
	r.text.TextSize = theme.CaptionTextSize()
	r.text.Refresh()
}

func (r *sidebarHeaderRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.text} }
func (r *sidebarHeaderRenderer) Destroy()                     {}

// sidebarItem is a location row: icon and name, with a hover tint, the
// active highlight and the keyboard focus ring drawn by the row itself.
type sidebarItem struct {
	widget.BaseWidget
	list    *sidebarList
	id      int
	hovered bool
	// truncated is set by the renderer when the name is shortened; the
	// tooltip then shows it in full.
	truncated bool
}

func newSidebarItem(l *sidebarList, id int) *sidebarItem {
	i := &sidebarItem{list: l, id: id}
	i.ExtendBaseWidget(i)
	return i
}

func (i *sidebarItem) row() sidebarRow { return i.list.rows[i.id] }

func (i *sidebarItem) Tapped(*fyne.PointEvent) {
	i.list.tips.hide()
	i.list.onActivate(i.id, false)
}

// MouseIn tints the row and offers its path in a tooltip. A name cut short
// is shown in full, with the path beside it, and a muted row says why.
func (i *sidebarItem) MouseIn(*desktop.MouseEvent) {
	i.hovered = true
	i.Refresh()
	row := i.row()
	label, hint := displayPath(row.uri), ""
	if i.truncated {
		label, hint = row.title, label
	}
	if !row.available {
		hint = lang.L("Unavailable")
	}
	i.list.tips.hoverIn(i, label, hint)
}

func (i *sidebarItem) MouseMoved(*desktop.MouseEvent) {}

func (i *sidebarItem) MouseOut() {
	i.hovered = false
	i.Refresh()
	i.list.tips.hoverOut(i)
}

var (
	_ fyne.Tappable     = (*sidebarItem)(nil)
	_ desktop.Hoverable = (*sidebarItem)(nil)
)

func (i *sidebarItem) CreateRenderer() fyne.WidgetRenderer {
	r := &sidebarItemRenderer{
		item: i,
		bg:   canvas.NewRectangle(color.Transparent),
		ring: canvas.NewRectangle(color.Transparent),
		icon: widget.NewIcon(nil),
		text: canvas.NewText("", color.Transparent),
	}
	r.ring.StrokeWidth = 2
	r.Refresh()
	return r
}

type sidebarItemRenderer struct {
	item           *sidebarItem
	bg, ring       *canvas.Rectangle
	icon           *widget.Icon
	text           *canvas.Text
	title          string
	textX, textMax float32
}

func (r *sidebarItemRenderer) Layout(size fyne.Size) {
	radius := theme.SelectionRadiusSize()
	r.bg.CornerRadius = radius
	r.bg.Resize(size)
	inset := r.ring.StrokeWidth / 2
	r.ring.CornerRadius = radius
	r.ring.Move(fyne.NewPos(inset, inset))
	r.ring.Resize(size.SubtractWidthHeight(inset*2, inset*2))

	inner := theme.InnerPadding()
	s := theme.IconInlineSize()
	r.icon.Resize(fyne.NewSquareSize(s))
	r.icon.Move(fyne.NewPos(inner, (size.Height-s)/2))

	r.textX = inner + s + inner
	r.textMax = size.Width - r.textX - inner
	r.fitText()
}

// fitText shortens the name to the room left beside the icon.
func (r *sidebarItemRenderer) fitText() {
	r.text.Text = ellipsizeStyled(r.title, r.textMax, theme.TextSize(), fyne.TextStyle{})
	r.item.truncated = r.text.Text != r.title
	ts := r.text.MinSize()
	r.text.Resize(ts)
	r.text.Move(fyne.NewPos(r.textX, (r.item.Size().Height-ts.Height)/2))
}

func (r *sidebarItemRenderer) MinSize() fyne.Size {
	return fyne.NewSize(theme.InnerPadding()*3+theme.IconInlineSize(), currentSidebarMetrics().rowH)
}

func (r *sidebarItemRenderer) Refresh() {
	l := r.item.list
	if r.item.id >= len(l.rows) {
		return
	}
	row := r.item.row()
	active := l.active == r.item.id
	cursor := l.focused && l.cursor == r.item.id

	switch {
	case active:
		r.bg.FillColor = theme.Color(theme.ColorNameSelection)
	case r.item.hovered:
		r.bg.FillColor = theme.Color(theme.ColorNameHover)
	default:
		r.bg.FillColor = color.Transparent
	}
	r.ring.StrokeColor = theme.Color(theme.ColorNamePrimary)
	r.ring.Hidden = !cursor

	// A location that does not answer is muted, not disabled: it stays
	// readable, and clicking it tries again.
	icon, ink := row.icon, theme.ColorNameForeground
	switch {
	case !row.available:
		ink = theme.ColorNamePlaceHolder
		if icon != nil {
			icon = theme.NewColoredResource(icon, ink)
		}
	case active && icon != nil:
		icon = theme.NewPrimaryThemedResource(icon)
	}
	r.icon.Resource = icon
	if row.available {
		r.text.Color = theme.Color(ink)
	} else {
		r.text.Color = mutedText()
	}
	r.text.TextSize = theme.TextSize()
	r.title = row.title

	r.Layout(r.item.Size())
	for _, o := range []fyne.CanvasObject{r.bg, r.ring, r.icon, r.text} {
		o.Refresh()
	}
}

func (r *sidebarItemRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.ring, r.icon, r.text}
}

func (r *sidebarItemRenderer) Destroy() {}
