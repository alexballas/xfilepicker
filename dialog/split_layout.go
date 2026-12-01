package dialog

import (
	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

const (
	sidebarWidthKey     = "xfilepicker:sidebarWidth"
	defaultSidebarWidth = 200
	minSidebarWidth     = 160
	maxSidebarWidth     = 320
	// minContentWidth keeps the listing usable while the divider is dragged.
	minContentWidth  = 240
	splitHandleWidth = 8
)

// sidebarSplit places the sidebar and the content side by side, divided by a
// 1px line that can be dragged to resize the sidebar. Its objects are, in
// order: sidebar, content, divider (so Tab goes from the sidebar to the
// content, and the divider's grab area sits on top of the content edge).
type sidebarSplit struct {
	width     float32 // preferred sidebar width
	collapsed bool

	sidebar, content fyne.CanvasObject
	handle           *splitHandle
	box              *fyne.Container
}

func newSidebarSplit(sidebar, content fyne.CanvasObject, width float32, onWidthChosen func(float32)) *sidebarSplit {
	s := &sidebarSplit{width: clampSidebarWidth(width), sidebar: sidebar, content: content}
	s.handle = newSplitHandle(s, onWidthChosen)
	s.box = container.New(s, sidebar, content, s.handle)
	return s
}

// bodyBleed is the spacing the dialog's border layout leaves between the
// header and footer rules and the body. The sidebar's tint and the divider
// line are drawn across it, so the pane runs from rule to rule.
func bodyBleed() float32 { return theme.Padding() }

func clampSidebarWidth(w float32) float32 {
	return fyne.Max(minSidebarWidth, fyne.Min(w, maxSidebarWidth))
}

// sidebarWidth is the width the sidebar gets out of total.
func (s *sidebarSplit) sidebarWidth(total float32) float32 {
	if s.collapsed {
		return 0
	}
	return fyne.Max(0, fyne.Min(s.width, total-minContentWidth))
}

func (s *sidebarSplit) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	w := s.sidebarWidth(size.Width)
	s.sidebar.Move(fyne.NewPos(0, 0))
	s.sidebar.Resize(fyne.NewSize(w, size.Height))

	line := theme.SeparatorThicknessSize()
	s.handle.Move(fyne.NewPos(w+line/2-splitHandleWidth/2, 0))
	s.handle.Resize(fyne.NewSize(splitHandleWidth, size.Height))

	x := w
	if !s.collapsed {
		x += line
	}
	s.content.Move(fyne.NewPos(x, 0))
	s.content.Resize(fyne.NewSize(size.Width-x, size.Height))
}

func (s *sidebarSplit) MinSize([]fyne.CanvasObject) fyne.Size {
	min := s.content.MinSize()
	if !s.collapsed {
		sb := s.sidebar.MinSize()
		min.Width += fyne.Max(sb.Width, minSidebarWidth) + theme.SeparatorThicknessSize()
		min.Height = fyne.Max(min.Height, sb.Height)
	}
	return min
}

// setCollapsed hides the sidebar (and its divider) for narrow dialogs.
func (s *sidebarSplit) setCollapsed(on bool) {
	if s.collapsed == on {
		return
	}
	s.collapsed = on
	setVisible(s.sidebar, !on)
	setVisible(s.handle, !on)
	s.box.Refresh()
}

// splitHandle is the divider: a 1px separator line centred in a wider,
// invisible grab area. Hovering or dragging it shows the resize cursor and
// tints the line with the accent colour.
type splitHandle struct {
	widget.BaseWidget
	split    *sidebarSplit
	onChosen func(float32)

	hovered, dragging bool
	startWidth, dx    float32
}

func newSplitHandle(s *sidebarSplit, onChosen func(float32)) *splitHandle {
	h := &splitHandle{split: s, onChosen: onChosen}
	h.ExtendBaseWidget(h)
	return h
}

func (h *splitHandle) active() bool { return h.hovered || h.dragging }

func (h *splitHandle) Cursor() desktop.Cursor { return desktop.HResizeCursor }

func (h *splitHandle) MouseIn(*desktop.MouseEvent) {
	h.hovered = true
	h.Refresh()
}

func (h *splitHandle) MouseMoved(*desktop.MouseEvent) {}

func (h *splitHandle) MouseOut() {
	h.hovered = false
	h.Refresh()
}

func (h *splitHandle) Dragged(ev *fyne.DragEvent) {
	s := h.split
	if !h.dragging {
		h.dragging = true
		h.startWidth = s.sidebarWidth(s.box.Size().Width)
		h.dx = 0
		h.Refresh()
	}
	// Track the pointer from where the drag began so clamping at a limit
	// does not make the divider drift away from it.
	h.dx += ev.Dragged.DX
	if w := clampSidebarWidth(h.startWidth + h.dx); w != s.width {
		s.width = w
		s.box.Refresh()
	}
}

func (h *splitHandle) DragEnd() {
	h.dragging = false
	h.Refresh()
	if h.onChosen != nil {
		h.onChosen(h.split.width)
	}
}

func (h *splitHandle) CreateRenderer() fyne.WidgetRenderer {
	r := &splitHandleRenderer{h: h, line: canvas.NewRectangle(nil)}
	r.Refresh()
	return r
}

type splitHandleRenderer struct {
	h    *splitHandle
	line *canvas.Rectangle
}

// Layout runs the line from the header rule to the footer rule, across the
// spacing the dialog leaves above and below the body (see bodyBleed).
func (r *splitHandleRenderer) Layout(size fyne.Size) {
	w := theme.SeparatorThicknessSize()
	if r.h.active() {
		w *= 2 // a touch bolder while it is being grabbed
	}
	bleed := bodyBleed()
	r.line.Move(fyne.NewPos((size.Width-w)/2, -bleed))
	r.line.Resize(fyne.NewSize(w, size.Height+bleed*2))
}

func (r *splitHandleRenderer) MinSize() fyne.Size { return fyne.NewSize(splitHandleWidth, 0) }

func (r *splitHandleRenderer) Refresh() {
	r.line.FillColor = theme.Color(theme.ColorNameSeparator)
	if r.h.active() {
		r.line.FillColor = theme.Color(theme.ColorNamePrimary)
	}
	r.Layout(r.h.Size())
	r.line.Refresh()
}

func (r *splitHandleRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.line} }
func (r *splitHandleRenderer) Destroy()                     {}

var (
	_ fyne.Draggable     = (*splitHandle)(nil)
	_ desktop.Hoverable  = (*splitHandle)(nil)
	_ desktop.Cursorable = (*splitHandle)(nil)
)
