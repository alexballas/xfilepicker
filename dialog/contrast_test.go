package dialog

import (
	"testing"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/test"
	"github.com/alexballas/refyne/v2/theme"
)

// Informative muted, warning and error text reads at WCAG AA in both
// variants; colours that already do are left alone.
func TestReadableColor_MeetsContrast(t *testing.T) {
	test.NewTempApp(t)
	th := theme.DefaultTheme()
	names := []fyne.ThemeColorName{theme.ColorNamePlaceHolder, theme.ColorNameWarning, theme.ColorNameError}
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		bg := th.Color(theme.ColorNameBackground, variant)
		for _, name := range names {
			c := readableColor(th, name, variant)
			if r := contrastRatio(c, bg); r < 4.5 {
				t.Errorf("variant %d %s: contrast %.2f", variant, name, r)
			}
			if orig := th.Color(name, variant); contrastRatio(orig, bg) >= minTextContrast && c != orig {
				t.Errorf("variant %d %s: a readable colour should be kept", variant, name)
			}
		}
	}
	// The light theme's #888 placeholder fails on white, so it changes.
	if c := readableColor(th, theme.ColorNamePlaceHolder, theme.VariantLight); c == th.Color(theme.ColorNamePlaceHolder, theme.VariantLight) {
		t.Fatal("the light placeholder grey should be darkened for text")
	}
}
