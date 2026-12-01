package dialog

import (
	"image/color"
	"math"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/theme"
)

// minTextContrast is the contrast informative text keeps against the
// background: WCAG AA's 4.5:1, with room for the slightly tinted panels
// (sidebar, footer) drawn over the theme background.
const minTextContrast = 5.0

// readableColor is th's colour name for text, darkened (light themes) or
// lightened (dark themes) just enough to read at minTextContrast on the
// background. The default light theme's placeholder grey (#888 on white,
// 3.5:1), warning orange (2.2:1) and error red (3.7:1) are too faint for
// text that carries information; colours that already read well are kept.
func readableColor(th fyne.Theme, name fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	c := th.Color(name, v)
	bg := th.Color(theme.ColorNameBackground, v)
	if contrastRatio(c, bg) >= minTextContrast {
		return c
	}
	toward := color.Color(color.Black)
	if luminance(bg) < 0.5 {
		toward = color.White
	}
	for t := 0.1; t < 1; t += 0.05 {
		if m := mixColor(c, toward, t); contrastRatio(m, bg) >= minTextContrast {
			return m
		}
	}
	return toward
}

// mutedText is the colour of secondary text that informs (column titles,
// sizes and dates, section headers, the footer's counts): the placeholder
// grey, made readable.
func mutedText() color.Color {
	return readableColor(fyne.CurrentApp().Settings().Theme(), theme.ColorNamePlaceHolder, currentVariant())
}

func currentVariant() fyne.ThemeVariant {
	return fyne.CurrentApp().Settings().ThemeVariant()
}

// readableTheme is the app theme with the colours a Label draws its muted,
// warning and danger text in made readable (see readableColor). It is
// applied with container.NewThemeOverride to the labels that need it only,
// so disabled controls and real placeholders keep their faint look.
type readableTheme struct{}

func (readableTheme) base() fyne.Theme { return fyne.CurrentApp().Settings().Theme() }

func (t readableTheme) Color(name fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameDisabled: // a LowImportance label
		return readableColor(t.base(), theme.ColorNamePlaceHolder, v)
	case theme.ColorNameWarning, theme.ColorNameError:
		return readableColor(t.base(), name, v)
	}
	return t.base().Color(name, v)
}

func (t readableTheme) Font(s fyne.TextStyle) fyne.Resource     { return t.base().Font(s) }
func (t readableTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return t.base().Icon(n) }
func (t readableTheme) Size(n fyne.ThemeSizeName) float32       { return t.base().Size(n) }

// luminance is the WCAG relative luminance of c.
func luminance(c color.Color) float64 {
	r, g, b, _ := color.NRGBAModel.Convert(c).RGBA()
	lin := func(v uint32) float64 {
		s := float64(v>>8) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func contrastRatio(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// mixColor blends a towards b by t (0..1), keeping a's opacity.
func mixColor(a, b color.Color, t float64) color.Color {
	ca := color.NRGBAModel.Convert(a).(color.NRGBA)
	cb := color.NRGBAModel.Convert(b).(color.NRGBA)
	mix := func(x, y uint8) uint8 { return uint8(math.Round(float64(x)*(1-t) + float64(y)*t)) }
	return color.NRGBA{R: mix(ca.R, cb.R), G: mix(ca.G, cb.G), B: mix(ca.B, cb.B), A: ca.A}
}
