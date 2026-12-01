package dialog

import (
	"image/color"
	"time"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// tooltipDelay is how long the pointer has to rest on a control before its
// tooltip appears.
const tooltipDelay = 600 * time.Millisecond

// startTooltipTimer runs fn on the UI thread after d and returns a function
// that cancels it. Tests replace it to fire timers on their own goroutine.
var startTooltipTimer = func(d time.Duration, fn func()) (stop func()) {
	t := time.AfterFunc(d, func() { fyne.Do(fn) })
	return func() { t.Stop() }
}

// flashDuration is how long a confirmation such as "Path copied" stays up.
const flashDuration = 1500 * time.Millisecond

// tooltipWarmPeriod: right after a tooltip hides because the pointer moved
// on, the next control's tooltip shows at once, so running the pointer along
// the toolbar reads each label without waiting again.
const tooltipWarmPeriod = 500 * time.Millisecond

// tooltips draws hover tooltips, and error callouts under inputs, on a layer
// above the dialog's content. refyne has no tooltip widget, and a PopUp would
// swallow the next click, so the layer holds only rectangles and text: it is
// never a pointer target and clicks fall through to the controls beneath.
//
// All methods are safe on a nil *tooltips (widgets built without a dialog).
type tooltips struct {
	layer *fyne.Container // the dialog root's top layer
	root  fyne.CanvasObject

	tip, callout *bubble
	// toast confirms an action that shows nothing by itself (a copy).
	toast     *bubble
	stopToast func()
	toastSeq  int // invalidates a hide that fires after a newer toast

	anchor    fyne.CanvasObject // control the pending or shown tooltip belongs to
	label     string
	hint      string
	stopTimer func()
	seq       int // invalidates timers that fire after the pointer moved on
	hiddenAt  time.Time

	calloutAnchor fyne.CanvasObject
}

func newTooltips(root fyne.CanvasObject) *tooltips {
	t := &tooltips{root: root, tip: newBubble(false), callout: newBubble(true), toast: newBubble(false)}
	t.layer = container.NewWithoutLayout(t.tip.objects()...)
	t.layer.Objects = append(t.layer.Objects, t.callout.objects()...)
	t.layer.Objects = append(t.layer.Objects, t.toast.objects()...)
	return t
}

// hoverIn starts the tooltip for anchor: label, then hint (a shortcut) in a
// dimmer tone.
func (t *tooltips) hoverIn(anchor fyne.CanvasObject, label, hint string) {
	if t == nil || label == "" {
		return
	}
	warm := !t.hiddenAt.IsZero() && time.Since(t.hiddenAt) < tooltipWarmPeriod
	t.cancel()
	t.anchor, t.label, t.hint = anchor, label, hint
	if warm || t.tip.visible() {
		t.show()
		return
	}
	seq := t.seq
	t.stopTimer = startTooltipTimer(tooltipDelay, func() {
		if t.seq == seq && t.anchor == anchor {
			t.show()
		}
	})
}

// hoverOut hides anchor's tooltip when the pointer leaves it.
func (t *tooltips) hoverOut(anchor fyne.CanvasObject) {
	if t == nil || t.anchor != anchor {
		return
	}
	if t.tip.visible() {
		t.hiddenAt = time.Now()
	}
	t.cancel()
	t.anchor = nil
	t.tip.setVisible(false)
}

// hide removes the tooltip at once, for clicks, menus, resizes and closing.
// A click also ends the warm period: the next tooltip waits again.
func (t *tooltips) hide() {
	if t == nil {
		return
	}
	t.cancel()
	t.anchor = nil
	t.hiddenAt = time.Time{}
	t.tip.setVisible(false)
}

// tipVisible reports whether a tooltip is showing.
func (t *tooltips) tipVisible() bool {
	return t != nil && t.tip.visible()
}

// flash shows msg briefly, centred near the bottom of anchor (the listing),
// like a toast. A new message replaces the one showing.
func (t *tooltips) flash(anchor fyne.CanvasObject, msg string) {
	if t == nil || t.root == nil || fyne.CurrentApp().Driver().CanvasForObject(anchor) == nil {
		return
	}
	t.hideFlash()
	t.toast.set(msg, "")
	d := fyne.CurrentApp().Driver()
	pos := d.AbsolutePositionForObject(anchor).Subtract(d.AbsolutePositionForObject(t.root))
	a := anchor.Size()
	size := t.toast.minSize()
	size.Height += theme.Padding() * 2
	size.Width += theme.InnerPadding() * 2
	t.toast.box.CornerRadius = size.Height / 2
	t.toast.layout(fyne.NewPos(pos.X+(a.Width-size.Width)/2, pos.Y+a.Height-size.Height-theme.Padding()*4), size)
	t.toast.setVisible(true)
	seq := t.toastSeq
	t.stopToast = startTooltipTimer(flashDuration, func() {
		// A stopped timer may already have queued its hide on the UI
		// thread; it must not cut a newer toast short.
		if t.toastSeq == seq {
			t.hideFlash()
		}
	})
}

// hideFlash removes the toast, if any.
func (t *tooltips) hideFlash() {
	if t == nil {
		return
	}
	t.toastSeq++
	if t.stopToast != nil {
		t.stopToast()
		t.stopToast = nil
	}
	t.toast.setVisible(false)
}

func (t *tooltips) cancel() {
	t.seq++
	if t.stopTimer != nil {
		t.stopTimer()
		t.stopTimer = nil
	}
}

func (t *tooltips) show() {
	if t.anchor == nil || !t.anchor.Visible() || fyne.CurrentApp().Driver().CanvasForObject(t.anchor) == nil {
		return
	}
	t.tip.set(t.label, t.hint)
	t.place(t.tip, t.anchor)
	t.tip.setVisible(true)
}

// showCallout attaches an error message under anchor until hideCallout.
func (t *tooltips) showCallout(anchor fyne.CanvasObject, msg string) {
	if t == nil {
		return
	}
	t.calloutAnchor = anchor
	t.callout.set(msg, "")
	t.place(t.callout, anchor)
	t.callout.setVisible(true)
}

func (t *tooltips) hideCallout() {
	if t == nil {
		return
	}
	t.calloutAnchor = nil
	t.callout.setVisible(false)
}

// reposition keeps a shown callout attached to its input after a resize;
// tooltips simply hide.
func (t *tooltips) reposition() {
	if t == nil {
		return
	}
	t.hide()
	t.hideFlash()
	if t.calloutAnchor != nil && t.callout.visible() {
		t.place(t.callout, t.calloutAnchor)
	}
}

// place puts b below anchor, centred on it for tooltips and aligned with its
// leading edge for callouts, kept inside the dialog; above it if there is no
// room below.
func (t *tooltips) place(b *bubble, anchor fyne.CanvasObject) {
	d := fyne.CurrentApp().Driver()
	pos := d.AbsolutePositionForObject(anchor).Subtract(d.AbsolutePositionForObject(t.root))
	a := anchor.Size()
	room := t.root.Size()
	size := b.minSize()
	gap := theme.Padding()

	x := pos.X + (a.Width-size.Width)/2
	if b.isError {
		x = pos.X
	}
	x = fyne.Max(gap, fyne.Min(x, room.Width-size.Width-gap))
	y := pos.Y + a.Height + gap
	if y+size.Height > room.Height-gap {
		y = pos.Y - size.Height - gap
	}
	b.layout(fyne.NewPos(x, y), size)
}

// bubble is a rounded box with a line of caption text and an optional dimmer
// hint. Tooltips use the inverted foreground colours, like most desktops do,
// so they stand apart from the content; error callouts use the error colour.
type bubble struct {
	isError bool
	box     *canvas.Rectangle
	text    *canvas.Text
	hint    *canvas.Text
}

func newBubble(isError bool) *bubble {
	b := &bubble{isError: isError, box: canvas.NewRectangle(nil), text: canvas.NewText("", nil), hint: canvas.NewText("", nil)}
	b.setVisible(false)
	return b
}

func (b *bubble) objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{b.box, b.text, b.hint}
}

func (b *bubble) visible() bool { return b.box.Visible() }

func (b *bubble) setVisible(on bool) {
	for _, o := range b.objects() {
		if on {
			o.Show()
		} else {
			o.Hide()
		}
	}
	if on && b.hint.Text == "" {
		b.hint.Hide()
	}
}

// set fills in the text and the current theme's colours.
func (b *bubble) set(text, hint string) {
	fill, ink := theme.Color(theme.ColorNameForeground), theme.Color(theme.ColorNameBackground)
	if b.isError {
		fill, ink = theme.Color(theme.ColorNameError), theme.Color(theme.ColorNameForegroundOnError)
	}
	b.box.FillColor = fill
	b.box.CornerRadius = theme.InputRadiusSize()
	b.text.Text, b.text.Color = text, ink
	b.hint.Text, b.hint.Color = hint, withAlpha(ink, 0xa8)
	for _, t := range []*canvas.Text{b.text, b.hint} {
		t.TextSize = theme.CaptionTextSize()
		if b.isError {
			t.TextStyle.Bold = true
		}
	}
}

func (b *bubble) minSize() fyne.Size {
	pad := theme.InnerPadding()
	w := b.text.MinSize().Width
	if b.hint.Text != "" {
		w += pad + b.hint.MinSize().Width
	}
	return fyne.NewSize(w+pad*2, b.text.MinSize().Height+theme.Padding()*2.5)
}

func (b *bubble) layout(pos fyne.Position, size fyne.Size) {
	pad := theme.InnerPadding()
	b.box.Move(pos)
	b.box.Resize(size)
	ts := b.text.MinSize()
	y := pos.Y + (size.Height-ts.Height)/2
	if b.hint.Text == "" {
		pad = (size.Width - ts.Width) / 2 // centred, whatever the box's size
	}
	b.text.Move(fyne.NewPos(pos.X+pad, y))
	b.text.Resize(ts)
	b.hint.Move(fyne.NewPos(pos.X+pad+ts.Width+pad, y))
	b.hint.Resize(b.hint.MinSize())
	for _, o := range b.objects() {
		o.Refresh()
	}
}

// tipButton is a flat button that shows a tooltip (its name and shortcut)
// while hovered.
type tipButton struct {
	widget.Button
	tip, hint string
	tips      *tooltips
	// keys, when set, takes the keys a focused button has no use for, so
	// Escape, the dialog's shortcuts and type-to-search work wherever Tab
	// has moved the keyboard.
	keys keyRouter
	// minWidth reserves room for the button's longest label, so changing
	// the label does not move its neighbours.
	minWidth float32
}

func (b *tipButton) MinSize() fyne.Size {
	s := b.Button.MinSize()
	s.Width = max(s.Width, b.minWidth)
	return s
}

// TypedKey presses the button with Space or Return (refyne's Button only
// knows Space) and hands other keys to the dialog.
func (b *tipButton) TypedKey(ev *fyne.KeyEvent) {
	switch ev.Name {
	case fyne.KeySpace, fyne.KeyReturn, fyne.KeyEnter:
		b.Tapped(nil)
		return
	}
	if b.keys != nil && b.keys.handleViewKey(ev) {
		return
	}
	b.Button.TypedKey(ev)
}

// TypedShortcut runs the dialog's shortcuts; a plain Button is not
// Shortcutable, so refyne would send them to the window canvas instead.
func (b *tipButton) TypedShortcut(s fyne.Shortcut) {
	if b.keys != nil {
		b.keys.handleViewShortcut(s)
	}
}

// TypedRune starts a search, as typing does anywhere else in the dialog.
func (b *tipButton) TypedRune(r rune) {
	if b.keys != nil && r != ' ' {
		b.keys.appendRuneToSearch(r)
	}
}

var _ fyne.Shortcutable = (*tipButton)(nil)

// tapBackstop is an invisible layer under the dialog's content. It takes
// the clicks nothing else does (labels, padding, gaps between controls),
// which refyne answers by clearing the focus, and runs onTap so the dialog
// can hand the keyboard back to the file view.
type tapBackstop struct {
	widget.BaseWidget
	onTap func()
}

func newTapBackstop(onTap func()) *tapBackstop {
	b := &tapBackstop{onTap: onTap}
	b.ExtendBaseWidget(b)
	return b
}

func (b *tapBackstop) Tapped(*fyne.PointEvent) { b.onTap() }

func (b *tapBackstop) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func newTipButton(icon fyne.Resource, tip, hint string, tips *tooltips, tapped func()) *tipButton {
	b := &tipButton{tip: tip, hint: hint, tips: tips}
	b.Icon = icon
	b.OnTapped = tapped
	b.Importance = widget.LowImportance
	b.ExtendBaseWidget(b)
	return b
}

func (b *tipButton) MouseIn(ev *desktop.MouseEvent) {
	b.Button.MouseIn(ev)
	b.tips.hoverIn(b, b.tip, b.hint)
}

func (b *tipButton) MouseOut() {
	b.Button.MouseOut()
	b.tips.hoverOut(b)
}

func (b *tipButton) Tapped(ev *fyne.PointEvent) {
	b.tips.hide()
	b.Button.Tapped(ev)
}

// iconAction is a compact borderless icon button for use inside an entry
// (the search box's clear button), with a round hover highlight.
type iconAction struct {
	widget.BaseWidget
	icon    fyne.Resource
	tip     string
	tips    *tooltips
	onTap   func()
	hovered bool
}

func newIconAction(icon fyne.Resource, tip string, tips *tooltips, onTap func()) *iconAction {
	a := &iconAction{icon: icon, tip: tip, tips: tips, onTap: onTap}
	a.ExtendBaseWidget(a)
	return a
}

func (a *iconAction) Tapped(*fyne.PointEvent) {
	a.tips.hide()
	if a.onTap != nil {
		a.onTap()
	}
}

func (a *iconAction) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (a *iconAction) MouseIn(*desktop.MouseEvent) {
	a.hovered = true
	a.Refresh()
	a.tips.hoverIn(a, a.tip, "")
}

func (a *iconAction) MouseMoved(*desktop.MouseEvent) {}

func (a *iconAction) MouseOut() {
	a.hovered = false
	a.Refresh()
	a.tips.hoverOut(a)
}

func (a *iconAction) CreateRenderer() fyne.WidgetRenderer {
	r := &iconActionRenderer{a: a, bg: canvas.NewCircle(nil), icon: widget.NewIcon(nil)}
	r.Refresh()
	return r
}

var (
	_ fyne.Tappable      = (*iconAction)(nil)
	_ desktop.Hoverable  = (*iconAction)(nil)
	_ desktop.Cursorable = (*iconAction)(nil)
)

type iconActionRenderer struct {
	a    *iconAction
	bg   *canvas.Circle
	icon *widget.Icon
}

func (r *iconActionRenderer) MinSize() fyne.Size {
	return fyne.NewSquareSize(theme.IconInlineSize() + theme.Padding()*2)
}

func (r *iconActionRenderer) Layout(size fyne.Size) {
	d := fyne.Min(size.Width, size.Height) - theme.Padding()
	r.bg.Move(fyne.NewPos((size.Width-d)/2, (size.Height-d)/2))
	r.bg.Resize(fyne.NewSquareSize(d))
	s := theme.IconInlineSize() * 0.8
	r.icon.Move(fyne.NewPos((size.Width-s)/2, (size.Height-s)/2))
	r.icon.Resize(fyne.NewSquareSize(s))
}

func (r *iconActionRenderer) Refresh() {
	r.bg.FillColor = theme.Color(theme.ColorNameHover)
	r.bg.Hidden = !r.a.hovered
	r.bg.Refresh()
	r.icon.SetResource(theme.NewColoredResource(r.a.icon, theme.ColorNamePlaceHolder))
	r.Layout(r.a.Size())
}

func (r *iconActionRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.icon}
}

func (r *iconActionRenderer) Destroy() {}
