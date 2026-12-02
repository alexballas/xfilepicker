package dialog

import (
	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// segmentItem is one choice of a segmented control.
type segmentItem struct {
	icon fyne.Resource
	tip  string
	hint string // the shortcut, shown dimmer in the tooltip
}

// segmented is a row of icon choices with exactly one selected, drawn as a
// pill with a raised thumb under the selected choice (the Grid|List
// toggle). It always shows the current state, unlike a single toggle button
// that shows the state it would switch to.
type segmented struct {
	widget.BaseWidget
	items    []segmentItem
	selected int
	onSelect func(int)
	tips     *tooltips
	segments []*segment
}

func newSegmented(items []segmentItem, tips *tooltips, onSelect func(int)) *segmented {
	s := &segmented{items: items, onSelect: onSelect, tips: tips}
	for i := range items {
		s.segments = append(s.segments, newSegment(s, i))
	}
	s.ExtendBaseWidget(s)
	return s
}

// setSelected shows choice i as selected without calling onSelect.
func (s *segmented) setSelected(i int) {
	if s.selected == i {
		return
	}
	s.selected = i
	s.Refresh()
}

// choose handles a click on choice i. onSelect runs for the selected choice
// too: a click clears the canvas focus, so the caller still has to react.
func (s *segmented) choose(i int) {
	s.tips.hide()
	s.setSelected(i)
	if s.onSelect != nil {
		s.onSelect(i)
	}
}

func (s *segmented) CreateRenderer() fyne.WidgetRenderer {
	r := &segmentedRenderer{s: s, track: canvas.NewRectangle(nil), thumb: canvas.NewRectangle(nil)}
	r.Refresh()
	return r
}

type segmentedRenderer struct {
	s            *segmented
	track, thumb *canvas.Rectangle
}

// segmentSize is the size of one choice.
func segmentSize() fyne.Size {
	return fyne.NewSquareSize(theme.IconInlineSize() + theme.InnerPadding()*2)
}

func (r *segmentedRenderer) MinSize() fyne.Size {
	seg := segmentSize()
	return fyne.NewSize(seg.Width*float32(len(r.s.segments)), seg.Height)
}

func (r *segmentedRenderer) Layout(size fyne.Size) {
	r.track.Resize(size)
	n := float32(len(r.s.segments))
	if n == 0 {
		return
	}
	w := size.Width / n
	for i, seg := range r.s.segments {
		seg.Move(fyne.NewPos(w*float32(i), 0))
		seg.Resize(fyne.NewSize(w, size.Height))
	}
	inset := segmentInset()
	r.thumb.Move(fyne.NewPos(w*float32(r.s.selected)+inset, inset))
	r.thumb.Resize(fyne.NewSize(w-inset*2, size.Height-inset*2))
}

func (r *segmentedRenderer) Refresh() {
	r.track.FillColor = theme.Color(theme.ColorNameInputBackground)
	r.track.CornerRadius = theme.InputRadiusSize()
	r.thumb.FillColor = theme.Color(theme.ColorNameBackground)
	r.thumb.StrokeColor = theme.Color(theme.ColorNameInputBorder)
	r.thumb.StrokeWidth = 1
	r.thumb.CornerRadius = max(0, theme.InputRadiusSize()-segmentInset())
	for _, seg := range r.s.segments {
		seg.Refresh()
	}
	r.Layout(r.s.Size())
	r.track.Refresh()
	r.thumb.Refresh()
}

func (r *segmentedRenderer) Objects() []fyne.CanvasObject {
	objs := []fyne.CanvasObject{r.track, r.thumb}
	for _, seg := range r.s.segments {
		objs = append(objs, seg)
	}
	return objs
}

func (r *segmentedRenderer) Destroy() {}

// segment is one clickable choice of a segmented control.
type segment struct {
	widget.BaseWidget
	ctl     *segmented
	index   int
	hovered bool
}

func newSegment(ctl *segmented, index int) *segment {
	s := &segment{ctl: ctl, index: index}
	s.ExtendBaseWidget(s)
	return s
}

func (s *segment) Tapped(*fyne.PointEvent) { s.ctl.choose(s.index) }

func (s *segment) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (s *segment) MouseIn(*desktop.MouseEvent) {
	s.hovered = true
	s.Refresh()
	s.ctl.tips.hoverIn(s, s.ctl.items[s.index].tip, s.ctl.items[s.index].hint)
}

func (s *segment) MouseMoved(*desktop.MouseEvent) {}

func (s *segment) MouseOut() {
	s.hovered = false
	s.Refresh()
	s.ctl.tips.hoverOut(s)
}

var (
	_ fyne.Tappable      = (*segment)(nil)
	_ desktop.Hoverable  = (*segment)(nil)
	_ desktop.Cursorable = (*segment)(nil)
)

func (s *segment) CreateRenderer() fyne.WidgetRenderer {
	r := &segmentRenderer{seg: s, hover: canvas.NewRectangle(nil), icon: widget.NewIcon(nil)}
	r.Refresh()
	return r
}

type segmentRenderer struct {
	seg   *segment
	hover *canvas.Rectangle
	icon  *widget.Icon
}

// segmentInset is the gap between the track and a segment's thumb or hover.
func segmentInset() float32 { return theme.Padding() * 0.75 }

func (r *segmentRenderer) MinSize() fyne.Size { return segmentSize() }

func (r *segmentRenderer) Layout(size fyne.Size) {
	inset := segmentInset()
	r.hover.Move(fyne.NewSquareOffsetPos(inset))
	r.hover.Resize(fyne.NewSize(size.Width-inset*2, size.Height-inset*2))
	s := theme.IconInlineSize()
	r.icon.Move(fyne.NewPos((size.Width-s)/2, (size.Height-s)/2))
	r.icon.Resize(fyne.NewSquareSize(s))
}

func (r *segmentRenderer) Refresh() {
	selected := r.seg.ctl.selected == r.seg.index
	r.hover.FillColor = theme.Color(theme.ColorNameHover)
	r.hover.CornerRadius = max(0, theme.InputRadiusSize()-segmentInset())
	r.hover.Hidden = selected || !r.seg.hovered
	r.hover.Refresh()
	color := theme.ColorNamePlaceHolder
	if selected {
		color = theme.ColorNameForeground
	}
	r.icon.SetResource(theme.NewColoredResource(r.seg.ctl.items[r.seg.index].icon, color))
	r.Layout(r.seg.Size())
}

func (r *segmentRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.hover, r.icon}
}

func (r *segmentRenderer) Destroy() {}
