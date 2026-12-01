package dialog

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/canvas"
	"github.com/alexballas/refyne/v2/driver/desktop"
	"github.com/alexballas/refyne/v2/lang"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
	"github.com/alexballas/refyne/v2/widget"
)

// pathSegment is one crumb of the path bar.
type pathSegment struct {
	label string // "" for an icon-only crumb
	icon  fyne.Resource
	tip   string // tooltip, for icon-only crumbs
	path  string // local path (forward slashes), for file URIs
	uri   fyne.URI
}

// maxPathSegments bounds the storage.Parent walk for non-file schemes.
const maxPathSegments = 64

// pathSegments splits u into crumbs, outermost first, without any I/O: a
// folder that cannot be read still gets its crumb (and fails when opened).
// Other schemes than file walk storage.Parent.
func pathSegments(u fyne.URI, home, goos string) []pathSegment {
	if u == nil {
		return nil
	}
	if u.Scheme() != "file" {
		return uriSegments(u)
	}
	p := u.Path()
	if goos == "windows" {
		if unc := uncPath(u); unc != "" {
			// A network path: the server is the URI's authority, which
			// the crumbs keep (see uncfs.go).
			p = unc
		}
	}
	segs := localSegments(p, home, goos)
	for i := range segs {
		segs[i].uri = storage.NewFileURI(segs[i].path)
	}
	return segs
}

// localSegments splits the local path p into crumbs. Paths inside home start
// at a Home crumb; others at the root: the computer ("/"), or on Windows a
// drive ("C:") or a share ("\\server\share"). Paths use forward slashes, as
// fyne URIs do. goos is runtime.GOOS, passed in for tests.
func localSegments(p, home, goos string) []pathSegment {
	p = strings.TrimSuffix(filepath.ToSlash(p), "/")
	home = strings.TrimSuffix(filepath.ToSlash(home), "/")
	hasPrefix := strings.HasPrefix
	if goos == "windows" {
		hasPrefix = func(s, prefix string) bool {
			return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
		}
	}

	var root pathSegment
	switch {
	case home != "" && hasPrefix(p, home) && (len(p) == len(home) || p[len(home)] == '/'):
		root = pathSegment{label: lang.L("Home"), icon: theme.HomeIcon(), path: home}
	case strings.HasPrefix(p, "//"):
		// A UNC path: \\server\share is one crumb.
		parts := strings.SplitN(p[2:], "/", 3)
		root.path = "//" + strings.Join(parts[:min(2, len(parts))], "/")
		root.label, root.icon = root.path, theme.StorageIcon()
		if goos == "windows" {
			root.label = strings.ReplaceAll(root.path, "/", `\`)
		}
	case goos == "windows" && len(p) >= 2 && p[1] == ':':
		root = pathSegment{label: strings.ToUpper(p[:2]), icon: theme.StorageIcon(), path: p[:2] + "/"}
	default:
		root = pathSegment{icon: theme.ComputerIcon(), tip: lang.L("Computer"), path: "/"}
	}

	segs := []pathSegment{root}
	base := root.path
	for _, name := range strings.Split(p[min(len(base), len(p)):], "/") {
		if name == "" {
			continue
		}
		if !strings.HasSuffix(base, "/") {
			base += "/"
		}
		base += name
		segs = append(segs, pathSegment{label: name, path: base})
	}
	return segs
}

// uriSegments walks a non-file URI up to its root.
func uriSegments(u fyne.URI) []pathSegment {
	var segs []pathSegment
	for cur := u; cur != nil && len(segs) < maxPathSegments; {
		segs = append(segs, pathSegment{label: cur.Name(), uri: cur})
		parent, err := storage.Parent(cur)
		if err != nil || parent == nil || parent.String() == cur.String() {
			break
		}
		cur = parent
	}
	for i, j := 0, len(segs)-1; i < j; i, j = i+1, j-1 {
		segs[i], segs[j] = segs[j], segs[i]
	}
	if root := &segs[0]; root.label == "" || root.label == "/" {
		root.label, root.icon = u.Authority(), theme.StorageIcon()
		if root.label == "" {
			root.label = u.Scheme()
		}
	}
	return segs
}

// crumbFit describes which crumbs fit the path bar. Crumbs [hideFrom,
// hideTo) collapse into a leading "…" crumb; when hideFrom is 0 the "…"
// comes first, otherwise it follows the first crumb. The last crumb, the
// current folder, is always shown, truncated to lastWidth if need be.
type crumbFit struct {
	hideFrom, hideTo int
	lastWidth        float32
}

func (c crumbFit) collapsed() bool { return c.hideTo > c.hideFrom }

// fitCrumbs chooses the crumbs to show for natural widths in avail space,
// with sep between crumbs and more the width of the "…" crumb. It hides as
// few ancestors as possible, the nearest ones last, and keeps the first crumb
// (Home or the root) as long as anything else besides the current folder can
// be shown.
func fitCrumbs(widths []float32, sep, more, avail float32) crumbFit {
	n := len(widths)
	if n == 0 {
		return crumbFit{}
	}
	last := widths[n-1]
	total := float32(0)
	for _, w := range widths {
		total += w
	}
	if total+float32(n-1)*sep <= avail {
		return crumbFit{lastWidth: last}
	}

	// Keep the first crumb and hide 1..k.
	for k := 1; k <= n-2; k++ {
		total -= widths[k]
		shown := n - k // crumbs still shown, plus the "…"
		if total+more+float32(shown)*sep <= avail {
			return crumbFit{hideFrom: 1, hideTo: k + 1, lastWidth: last}
		}
	}
	if n == 1 {
		return crumbFit{lastWidth: min(last, avail)}
	}
	// Only "… › current" is left, the current folder truncated if needed.
	return crumbFit{hideFrom: 0, hideTo: n - 1, lastWidth: max(0, min(last, avail-more-sep))}
}

// breadcrumb is the header's path bar: one flat crumb per folder from Home
// (or the root) to the current folder, separated by chevrons. Ancestors that
// do not fit collapse into a "…" menu. Clicking empty space or the current
// folder turns the bar into the location entry. It is not focusable: the
// keyboard reaches locations through the location entry instead.
type breadcrumb struct {
	widget.BaseWidget

	segs []pathSegment
	// version counts setDir calls, so the renderer rebuilds its crumbs only
	// when the path changed.
	version int

	onNavigate func(fyne.URI)
	onEdit     func()
	// onMore shows the collapsed ancestors (nearest first) below anchor.
	onMore func(segs []pathSegment, anchor fyne.CanvasObject)
	tips   *tooltips

	// hidden lists the collapsed ancestors; Layout updates it.
	hidden []pathSegment
}

func newBreadcrumb(onNavigate func(fyne.URI), onEdit func(), onMore func([]pathSegment, fyne.CanvasObject), tips *tooltips) *breadcrumb {
	b := &breadcrumb{onNavigate: onNavigate, onEdit: onEdit, onMore: onMore, tips: tips}
	b.ExtendBaseWidget(b)
	return b
}

// setDir shows the crumbs for u.
func (b *breadcrumb) setDir(u fyne.URI) {
	home, _ := os.UserHomeDir()
	b.segs = pathSegments(u, home, runtime.GOOS)
	b.version++
	b.Refresh()
}

// naturalWidth is the width that shows every crumb in full.
func (b *breadcrumb) naturalWidth() float32 {
	if len(b.segs) == 0 {
		return 0
	}
	w := theme.Padding()*2 + float32(len(b.segs)-1)*chevronSize()
	for i, seg := range b.segs {
		w += crumbWidth(seg, i == len(b.segs)-1)
	}
	return w
}

// Tapped on empty space edits the location.
func (b *breadcrumb) Tapped(*fyne.PointEvent) {
	if b.onEdit != nil {
		b.onEdit()
	}
}

// Cursor hints that the empty space takes typing.
func (b *breadcrumb) Cursor() desktop.Cursor { return desktop.TextCursor }

func (b *breadcrumb) CreateRenderer() fyne.WidgetRenderer {
	r := &breadcrumbRenderer{bar: b, bg: canvas.NewRectangle(theme.Color(theme.ColorNameInputBackground))}
	r.more = newCrumb(pathSegment{label: "…", tip: lang.L("Enclosing Folders")}, false, b.tips, func() {
		if b.onMore != nil && len(b.hidden) > 0 {
			ancestors := make([]pathSegment, len(b.hidden))
			for i, s := range b.hidden {
				ancestors[len(b.hidden)-1-i] = s
			}
			b.onMore(ancestors, r.more)
		}
	})
	r.Refresh()
	return r
}

var (
	_ fyne.Tappable      = (*breadcrumb)(nil)
	_ desktop.Cursorable = (*breadcrumb)(nil)
)

type breadcrumbRenderer struct {
	bar    *breadcrumb
	bg     *canvas.Rectangle
	crumbs []*crumb
	chevs  []*chevron
	more   *crumb
	built  int // the bar's version the crumbs were built for

	// objects is rebuilt by Layout to hold only what fits. Swapping the
	// renderer's own object list is what Layout is for; no widget is
	// shown, hidden or refreshed from here.
	objects []fyne.CanvasObject
}

func (r *breadcrumbRenderer) MinSize() fyne.Size {
	// Narrow enough for "… › current", truncated; the header gives the bar
	// whatever room is left.
	h := r.more.MinSize().Height
	return fyne.NewSize(r.more.MinSize().Width*2, h)
}

func (r *breadcrumbRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	r.objects = make([]fyne.CanvasObject, 1, len(r.crumbs)*2+1)
	r.objects[0] = r.bg
	if len(r.crumbs) == 0 {
		r.bar.hidden = nil
		return
	}

	inset := theme.Padding()
	sep := chevronSize()
	widths := make([]float32, len(r.crumbs))
	for i, c := range r.crumbs {
		widths[i] = c.MinSize().Width
	}
	fit := fitCrumbs(widths, sep, r.more.MinSize().Width, size.Width-inset*2)
	r.bar.hidden = r.bar.segs[fit.hideFrom:fit.hideTo]

	x := inset
	crumbH := size.Height - inset
	place := func(o fyne.CanvasObject, w, h float32) {
		o.Resize(fyne.NewSize(w, h))
		o.Move(fyne.NewPos(x, (size.Height-h)/2))
		r.objects = append(r.objects, o)
		x += w
	}
	chevron := func(i int) {
		place(r.chevs[i], sep, sep)
	}
	for i, c := range r.crumbs {
		switch {
		case fit.collapsed() && i == fit.hideFrom:
			if i > 0 {
				chevron(i - 1)
			}
			place(r.more, r.more.MinSize().Width, crumbH)
			continue
		case i > fit.hideFrom && i < fit.hideTo:
			continue
		}
		if i > 0 {
			chevron(i - 1)
		}
		w := widths[i]
		if i == len(r.crumbs)-1 {
			w = fit.lastWidth
		}
		place(c, w, crumbH)
	}
}

func (r *breadcrumbRenderer) Refresh() {
	r.bg.FillColor = theme.Color(theme.ColorNameInputBackground)
	r.bg.CornerRadius = theme.InputRadiusSize()
	r.bg.Refresh()

	if segs := r.bar.segs; r.built != r.bar.version {
		r.built = r.bar.version
		r.crumbs = r.crumbs[:0]
		r.chevs = r.chevs[:0]
		for i, seg := range segs {
			current := i == len(segs)-1
			onTap := func() {
				if current {
					r.bar.Tapped(nil) // the current folder: edit the location
				} else if r.bar.onNavigate != nil {
					r.bar.onNavigate(seg.uri)
				}
			}
			r.crumbs = append(r.crumbs, newCrumb(seg, current, r.bar.tips, onTap))
			if !current {
				r.chevs = append(r.chevs, newChevron())
			}
		}
	} else {
		for _, c := range r.crumbs {
			c.Refresh()
		}
		for _, c := range r.chevs {
			c.Refresh()
		}
	}
	r.more.Refresh()
	r.Layout(r.bar.Size())
	canvas.Refresh(r.bar)
}

func (r *breadcrumbRenderer) Objects() []fyne.CanvasObject { return r.objects }
func (r *breadcrumbRenderer) Destroy()                     {}

// chevronSize is the width (and height) of the separator between crumbs.
func chevronSize() float32 { return theme.IconInlineSize() * 0.75 }

// chevron is the "›" between crumbs, drawn as two thin strokes so it stays
// crisp and light at any scale (the theme's NavigateNext icon is an arrow).
type chevron struct {
	widget.BaseWidget
}

func newChevron() *chevron {
	c := &chevron{}
	c.ExtendBaseWidget(c)
	return c
}

func (c *chevron) CreateRenderer() fyne.WidgetRenderer {
	r := &chevronRenderer{c: c, upper: canvas.NewLine(nil), lower: canvas.NewLine(nil)}
	r.Refresh()
	return r
}

type chevronRenderer struct {
	c            *chevron
	upper, lower *canvas.Line
}

func (r *chevronRenderer) MinSize() fyne.Size { return fyne.NewSquareSize(chevronSize()) }

func (r *chevronRenderer) Layout(size fyne.Size) {
	// A narrow, light ">" centred in the box.
	w, h := size.Width/5, size.Height/3.5
	cx, cy := size.Width/2, size.Height/2
	left, tip := fyne.NewPos(cx-w/2, cy-h), fyne.NewPos(cx+w/2, cy)
	r.upper.Position1, r.upper.Position2 = left, tip
	r.lower.Position1, r.lower.Position2 = fyne.NewPos(cx-w/2, cy+h), tip
}

func (r *chevronRenderer) Refresh() {
	for _, l := range []*canvas.Line{r.upper, r.lower} {
		l.StrokeColor = theme.Color(theme.ColorNamePlaceHolder)
		l.StrokeWidth = 1.25
		l.Refresh()
	}
	r.Layout(r.c.Size())
}

func (r *chevronRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.upper, r.lower}
}

func (r *chevronRenderer) Destroy() {}

// crumb is one clickable folder in the path bar: an optional icon and a
// name, with a rounded hover highlight. The current folder is bold.
type crumb struct {
	widget.BaseWidget
	seg     pathSegment
	current bool
	onTap   func()
	tips    *tooltips
	hovered bool
	// truncated is set by the renderer when the name is shortened; the
	// tooltip then shows it in full.
	truncated bool
}

func newCrumb(seg pathSegment, current bool, tips *tooltips, onTap func()) *crumb {
	c := &crumb{seg: seg, current: current, tips: tips, onTap: onTap}
	c.ExtendBaseWidget(c)
	return c
}

func (c *crumb) Tapped(*fyne.PointEvent) {
	c.tips.hide()
	if c.onTap != nil {
		c.onTap()
	}
}

func (c *crumb) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (c *crumb) MouseIn(*desktop.MouseEvent) {
	c.hovered = true
	c.Refresh()
	switch {
	case c.seg.tip != "":
		c.tips.hoverIn(c, c.seg.tip, "")
	case c.truncated:
		c.tips.hoverIn(c, c.seg.label, "")
	}
}

func (c *crumb) MouseMoved(*desktop.MouseEvent) {}

func (c *crumb) MouseOut() {
	c.hovered = false
	c.Refresh()
	c.tips.hoverOut(c)
}

var (
	_ fyne.Tappable      = (*crumb)(nil)
	_ desktop.Hoverable  = (*crumb)(nil)
	_ desktop.Cursorable = (*crumb)(nil)
)

func (c *crumb) textStyle() fyne.TextStyle { return fyne.TextStyle{Bold: c.current} }

func (c *crumb) CreateRenderer() fyne.WidgetRenderer {
	r := &crumbRenderer{
		crumb: c,
		bg:    canvas.NewRectangle(theme.Color(theme.ColorNameHover)),
		text:  canvas.NewText(c.seg.label, theme.Color(theme.ColorNameForeground)),
	}
	r.text.TextStyle = c.textStyle()
	if c.seg.icon != nil {
		r.icon = widget.NewIcon(c.seg.icon)
	}
	r.Refresh()
	return r
}

type crumbRenderer struct {
	crumb *crumb
	bg    *canvas.Rectangle
	icon  *widget.Icon
	text  *canvas.Text
}

func (r *crumbRenderer) textWidth() float32 {
	return crumbTextWidth(r.crumb.seg, r.crumb.current)
}

func crumbTextWidth(seg pathSegment, current bool) float32 {
	if seg.label == "" {
		return 0
	}
	return fyne.MeasureText(seg.label, theme.TextSize(), fyne.TextStyle{Bold: current}).Width
}

// crumbWidth is the natural width of seg's crumb.
func crumbWidth(seg pathSegment, current bool) float32 {
	w := theme.InnerPadding()
	if seg.icon != nil {
		w += theme.IconInlineSize()
		if seg.label != "" {
			w += theme.Padding()
		}
	}
	return w + crumbTextWidth(seg, current)
}

func (r *crumbRenderer) MinSize() fyne.Size {
	h := textLineHeight()
	if r.icon != nil {
		h = fyne.Max(h, theme.IconInlineSize())
	}
	return fyne.NewSize(crumbWidth(r.crumb.seg, r.crumb.current), h+theme.Padding())
}

func (r *crumbRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	x := theme.InnerPadding() / 2
	if r.icon != nil {
		s := theme.IconInlineSize()
		r.icon.Resize(fyne.NewSquareSize(s))
		r.icon.Move(fyne.NewPos(x, (size.Height-s)/2))
		x += s + theme.Padding()
	}
	// Truncate when the bar gives less than the natural width.
	room := size.Width - x - theme.InnerPadding()/2
	r.text.Text = r.crumb.seg.label
	r.crumb.truncated = r.crumb.seg.label != "" && room < r.textWidth()
	if r.crumb.truncated {
		r.text.Text = ellipsizeStyled(r.crumb.seg.label, room, theme.TextSize(), r.crumb.textStyle())
	}
	ts := r.text.MinSize()
	r.text.Resize(ts)
	r.text.Move(fyne.NewPos(x, (size.Height-ts.Height)/2))
}

func (r *crumbRenderer) Refresh() {
	r.bg.FillColor = theme.Color(theme.ColorNameHover)
	r.bg.CornerRadius = theme.SelectionRadiusSize()
	r.bg.Hidden = !r.crumb.hovered
	r.bg.Refresh()
	r.text.Color = theme.Color(theme.ColorNameForeground)
	r.text.TextSize = theme.TextSize()
	r.text.TextStyle = r.crumb.textStyle()
	if r.icon != nil {
		r.icon.Refresh()
	}
	r.Layout(r.crumb.Size())
	r.text.Refresh()
}

func (r *crumbRenderer) Objects() []fyne.CanvasObject {
	if r.icon != nil {
		return []fyne.CanvasObject{r.bg, r.icon, r.text}
	}
	return []fyne.CanvasObject{r.bg, r.text}
}

func (r *crumbRenderer) Destroy() {}
