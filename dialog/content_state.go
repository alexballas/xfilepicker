package dialog

import (
	"errors"
	"image/color"
	"io/fs"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// contentStateKind names the message shown in place of (or over) the listing.
type contentStateKind int

const (
	stateNone contentStateKind = iota
	stateLoading
	stateError
	stateNoResults
	stateNoFolders
	stateFilteredOut
	stateOnlyHidden
	stateEmpty
)

const (
	contentStateIconSize   float32 = 48
	contentStateMaxWidth   float32 = 380
	contentStateDimAlpha   uint8   = 0x99 // 60%: the old listing shows through while loading
	bannerTintAlpha        uint8   = 0x1f
	bannerStrokeAlpha      uint8   = 0x59
	contentStateVerticalAt float32 = 0.42 // a touch above centre reads as centred
)

// contentStateSpec describes one state: an icon, a title, a muted caption and
// an optional action button.
type contentStateSpec struct {
	kind     contentStateKind
	icon     fyne.Resource
	title    string
	caption  string
	action   string
	onAction func()
}

// contentState is the calm, centred message shown for loading, empty, no
// results, filtered, hidden-only and error states. It sits above the listing
// in the content stack but has nothing tappable except its button, and is
// never focusable, so marquee selection, Ctrl+scroll zoom and type-to-search
// keep working around it.
type contentState struct {
	widget.BaseWidget

	kind     contentStateKind
	onAction func()

	dim      *canvas.Rectangle
	card     *canvas.Rectangle // backs the loading spinner and caption
	activity *widget.Activity
	icon     *widget.Icon
	title    *widget.Label
	caption  *widget.RichText
	button   *tipButton
}

// newContentState builds the state; its button hands the keys it has no use
// for to keys, as the dialog's other buttons do.
func newContentState(keys keyRouter, tips *tooltips) *contentState {
	s := &contentState{
		dim:      canvas.NewRectangle(color.Transparent),
		card:     canvas.NewRectangle(color.Transparent),
		activity: widget.NewActivity(),
		icon:     widget.NewIcon(nil),
		title:    widget.NewLabelWithStyle("", fyne.TextAlignCenter, fyne.TextStyle{Bold: true}),
		caption:  widget.NewRichText(),
		button:   newKeyButton("", widget.MediumImportance, keys, tips, nil),
	}
	s.title.Wrapping = fyne.TextWrapWord
	s.caption.Wrapping = fyne.TextWrapWord
	s.button.OnTapped = func() {
		if s.onAction != nil {
			s.onAction()
		}
	}
	s.ExtendBaseWidget(s)
	s.Hide()
	return s
}

// show switches to spec, hiding the widget entirely for stateNone.
func (s *contentState) show(spec contentStateSpec) {
	s.kind = spec.kind
	s.onAction = spec.onAction

	loading := spec.kind == stateLoading
	if loading {
		s.activity.Start()
	} else {
		s.activity.Stop()
	}
	if spec.kind == stateNone {
		s.Hide()
		return
	}

	setVisible(s.dim, loading)
	setVisible(s.card, loading)
	setVisible(s.activity, loading)

	if spec.icon != nil {
		s.icon.SetResource(theme.NewColoredResource(spec.icon, theme.ColorNamePlaceHolder))
	}
	setVisible(s.icon, spec.icon != nil)

	s.title.SetText(spec.title)
	setVisible(s.title, spec.title != "")

	s.caption.Segments = []widget.RichTextSegment{&widget.TextSegment{
		Text: spec.caption,
		Style: widget.RichTextStyle{
			Alignment: fyne.TextAlignCenter,
			ColorName: theme.ColorNamePlaceHolder,
			SizeName:  theme.SizeNameText,
		},
	}}
	s.caption.Refresh()
	setVisible(s.caption, spec.caption != "")

	s.button.SetText(spec.action)
	setVisible(s.button, spec.action != "" && spec.onAction != nil)

	s.Show()
	s.Refresh()
}

func (s *contentState) CreateRenderer() fyne.WidgetRenderer {
	return &contentStateRenderer{s: s}
}

type contentStateRenderer struct {
	s *contentState
}

// Layout stacks the visible parts in a centred column no wider than
// contentStateMaxWidth. Wrapped text is measured at the column width.
func (r *contentStateRenderer) Layout(size fyne.Size) {
	s := r.s
	s.dim.Move(fyne.NewPos(0, 0))
	s.dim.Resize(size)

	pad := theme.Padding()
	colW := min(size.Width-pad*4, contentStateMaxWidth)
	if colW < 0 {
		colW = 0
	}

	type row struct {
		obj  fyne.CanvasObject
		size fyne.Size
		gap  float32 // space above this row
	}
	var rows []row
	total := float32(0)
	add := func(o fyne.CanvasObject, sz fyne.Size, gap float32) {
		if !o.Visible() {
			return
		}
		if len(rows) == 0 {
			gap = 0
		}
		rows = append(rows, row{o, sz, gap})
		total += gap + sz.Height
	}
	textRow := func(o fyne.CanvasObject) fyne.Size {
		// A wrapping text's MinSize height follows its current width.
		o.Resize(fyne.NewSize(colW, o.MinSize().Height))
		return fyne.NewSize(colW, o.MinSize().Height)
	}

	add(s.activity, fyne.NewSquareSize(contentStateIconSize*0.75), 0)
	add(s.icon, fyne.NewSquareSize(contentStateIconSize), 0)
	add(s.title, textRow(s.title), pad)
	// Both texts carry their own inner padding; pull the caption up so the
	// pair reads as one block.
	add(s.caption, textRow(s.caption), -pad*1.5)
	add(s.button, s.button.MinSize(), pad*2)

	y := max(0, (size.Height-total)*contentStateVerticalAt)
	top := y
	for _, rw := range rows {
		y += rw.gap
		rw.obj.Move(fyne.NewPos((size.Width-rw.size.Width)/2, y))
		rw.obj.Resize(rw.size)
		y += rw.size.Height
	}

	// The loading message sits over the dimmed listing; a solid card keeps
	// it legible above whatever item labels lie beneath.
	if s.card.Visible() {
		// A wrapping caption's MinSize is its widest word, so measure the
		// text itself.
		textW := fyne.MeasureText(s.caption.String(), theme.TextSize(), fyne.TextStyle{}).Width
		cardW := min(textW+theme.InnerPadding()*2+pad*6, colW)
		s.card.Move(fyne.NewPos((size.Width-cardW)/2, top-pad*3))
		s.card.Resize(fyne.NewSize(cardW, y-top+pad*5))
	}
}

// MinSize is zero: the state fills whatever the listing area is and must not
// force the dialog larger.
func (r *contentStateRenderer) MinSize() fyne.Size {
	return fyne.Size{}
}

func (r *contentStateRenderer) Refresh() {
	r.s.dim.FillColor = withAlpha(theme.Color(theme.ColorNameBackground), contentStateDimAlpha)
	r.s.dim.Refresh()
	r.s.card.FillColor = theme.Color(theme.ColorNameOverlayBackground)
	r.s.card.StrokeColor = theme.Color(theme.ColorNameSeparator)
	r.s.card.StrokeWidth = 1
	r.s.card.CornerRadius = theme.InputRadiusSize() * 2
	r.s.card.Refresh()
	r.Layout(r.s.Size())
	for _, o := range r.Objects()[2:] {
		o.Refresh()
	}
}

func (r *contentStateRenderer) Objects() []fyne.CanvasObject {
	s := r.s
	return []fyne.CanvasObject{s.dim, s.card, s.activity, s.icon, s.title, s.caption, s.button}
}

func (r *contentStateRenderer) Destroy() {
	r.s.activity.Stop()
}

// errorBanner is the non-modal strip above the listing that reports a failed
// navigation while the previous folder stays on screen.
type errorBanner struct {
	widget.BaseWidget

	onRetry func()

	bg      *canvas.Rectangle
	icon    *widget.Icon
	message *widget.Label
	retry   *tipButton
	dismiss *tipButton
	row     *fyne.Container
}

func newErrorBanner(keys keyRouter, tips *tooltips, onDismiss func()) *errorBanner {
	b := &errorBanner{
		bg:      canvas.NewRectangle(color.Transparent),
		icon:    widget.NewIcon(theme.NewColoredResource(theme.ErrorIcon(), theme.ColorNameError)),
		message: widget.NewLabel(""),
	}
	b.message.Truncation = fyne.TextTruncateEllipsis
	b.retry = newKeyButton(lang.L("Try Again"), widget.MediumImportance, keys, tips, func() {
		if b.onRetry != nil {
			b.onRetry()
		}
	})
	b.dismiss = newKeyButton(lang.L("Dismiss"), widget.LowImportance, keys, tips, onDismiss)
	b.row = container.NewBorder(nil, nil, b.icon, container.NewHBox(b.retry, b.dismiss), b.message)
	b.ExtendBaseWidget(b)
	return b
}

// set shows msg; the Try Again button is offered only when retry is non-nil.
func (b *errorBanner) set(msg string, retry func()) {
	b.onRetry = retry
	setVisible(b.retry, retry != nil)
	b.message.SetText(msg)
}

func (b *errorBanner) CreateRenderer() fyne.WidgetRenderer {
	return &errorBannerRenderer{b: b}
}

type errorBannerRenderer struct {
	b *errorBanner
}

func (r *errorBannerRenderer) Layout(size fyne.Size) {
	inset := theme.Padding()
	r.b.bg.Move(fyne.NewPos(0, 0))
	r.b.bg.Resize(size)
	r.b.row.Move(fyne.NewPos(inset, inset/2))
	r.b.row.Resize(size.Subtract(fyne.NewSize(inset*2, inset)))
}

func (r *errorBannerRenderer) MinSize() fyne.Size {
	inset := theme.Padding()
	return r.b.row.MinSize().Add(fyne.NewSize(inset*2, inset))
}

// Refresh re-reads the theme so the tint follows light/dark switches.
func (r *errorBannerRenderer) Refresh() {
	errColor := theme.Color(theme.ColorNameError)
	r.b.bg.FillColor = withAlpha(errColor, bannerTintAlpha)
	r.b.bg.StrokeColor = withAlpha(errColor, bannerStrokeAlpha)
	r.b.bg.StrokeWidth = 1
	r.b.bg.CornerRadius = theme.InputRadiusSize()
	r.b.bg.Refresh()
	r.b.row.Refresh()
}

func (r *errorBannerRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.b.bg, r.b.row}
}

func (r *errorBannerRenderer) Destroy() {}

// friendlyFileError is friendlyFSError for a file rather than a folder.
func friendlyFileError(err error) string {
	if errors.Is(err, fs.ErrNotExist) && !isServerUnreachable(err) {
		return lang.L("No such file or folder")
	}
	return friendlyFSError(err)
}

// friendlyFSError turns a listing error into a short, human sentence.
func friendlyFSError(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return lang.L("Permission denied")
	case isServerUnreachable(err):
		// Windows' own message ("The network path was not found"): the
		// folder may exist, but its server did not answer.
	case errors.Is(err, fs.ErrNotExist):
		return lang.L("Folder not found")
	case errors.Is(err, syscall.ENOTDIR):
		return lang.L("Not a folder")
	}
	// Drop the "open /long/path:" prefix; the folder is named separately.
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	msg := err.Error()
	if r, n := utf8.DecodeRuneInString(msg); n > 0 {
		msg = string(unicode.ToUpper(r)) + msg[n:]
	}
	return msg
}

func setVisible(o fyne.CanvasObject, visible bool) {
	if visible {
		o.Show()
	} else {
		o.Hide()
	}
}

// withAlpha returns c with its alpha replaced by a (c is treated as opaque).
func withAlpha(c color.Color, a uint8) color.Color {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	n.A = a
	return n
}
