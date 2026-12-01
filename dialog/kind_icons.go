package dialog

import (
	"fmt"
	"image/color"
	"regexp"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/theme"
)

// kindTint is a file family's icon colour in the light and dark variants.
// Like Nautilus' and Windows' icons, each family has its own hue, so a
// folder of mixed files scans by kind; the shades are chosen to read on
// both backgrounds. Unknown kinds stay neutral.
type kindTint struct{ light, dark color.NRGBA }

var kindTints = map[string]kindTint{
	"Image":        {color.NRGBA{0xc2, 0x3f, 0x86, 0xff}, color.NRGBA{0xf0, 0x88, 0xbd, 0xff}},
	"Audio":        {color.NRGBA{0xd9, 0x6c, 0x0f, 0xff}, color.NRGBA{0xf2, 0xa2, 0x4f, 0xff}},
	"Video":        {color.NRGBA{0x4a, 0x5b, 0xd0, 0xff}, color.NRGBA{0x96, 0xa5, 0xf7, 0xff}},
	"PDF Document": {color.NRGBA{0xd2, 0x3f, 0x37, 0xff}, color.NRGBA{0xf0, 0x7c, 0x73, 0xff}},
	"Plain Text":   {color.NRGBA{0x52, 0x6d, 0x9e, 0xff}, color.NRGBA{0x9d, 0xb3, 0xdb, 0xff}},
	"Markdown":     {color.NRGBA{0x52, 0x6d, 0x9e, 0xff}, color.NRGBA{0x9d, 0xb3, 0xdb, 0xff}},
	"Document":     {color.NRGBA{0x2f, 0x6f, 0xd0, 0xff}, color.NRGBA{0x7d, 0xaa, 0xf0, 0xff}},
	"Source Code":  {color.NRGBA{0x1c, 0x8a, 0x99, 0xff}, color.NRGBA{0x5c, 0xc3, 0xd0, 0xff}},
	"Archive":      {color.NRGBA{0xa8, 0x7a, 0x14, 0xff}, color.NRGBA{0xdd, 0xb0, 0x4c, 0xff}},
	"Spreadsheet":  {color.NRGBA{0x2c, 0x93, 0x45, 0xff}, color.NRGBA{0x62, 0xc9, 0x7c, 0xff}},
	"Presentation": {color.NRGBA{0xd5, 0x5a, 0x24, 0xff}, color.NRGBA{0xf2, 0x91, 0x68, 0xff}},
}

// neutralTint colours files of no known family.
var neutralTint = kindTint{color.NRGBA{0x6e, 0x76, 0x82, 0xff}, color.NRGBA{0xa9, 0xb0, 0xba, 0xff}}

// kindFamily names the family of a file from its extension ("Image",
// "Archive", ... as in kindNames), falling back on its MIME type.
func kindFamily(e *fileEntry) string {
	ext := strings.TrimPrefix(e.ext, ".")
	if imageExtensions[ext] {
		return "Image"
	}
	if kind, ok := kindNames[ext]; ok {
		return kind
	}
	switch e.mimeMain {
	case "image":
		return "Image"
	case "audio":
		return "Audio"
	case "video":
		return "Video"
	case "text":
		return "Plain Text"
	}
	return ""
}

// kindIcon is e's file glyph in its family's colour for the current theme
// variant. Folders keep their accent-coloured icon (see fileItem.showIcon).
func kindIcon(e *fileEntry) fyne.Resource {
	tint, ok := kindTints[kindFamily(e)]
	if !ok {
		tint = neutralTint
	}
	c := tint.light
	if fyne.CurrentApp().Settings().ThemeVariant() == theme.VariantDark {
		c = tint.dark
	}
	return newTintedIcon(e.iconResource(), c)
}

// svgFill matches the fill refyne writes into a themed SVG icon.
var svgFill = regexp.MustCompile(`fill="#[0-9a-fA-F]{6}"( fill-opacity="[0-9.]+")?`)

// tintedIcon paints a monochrome SVG icon in a fixed colour. Theme colours
// are limited to named roles (primary, error...), so the family hues are
// applied to the themed icon's SVG directly. A theme whose icons are not
// such SVGs keeps its own colours.
type tintedIcon struct {
	src  fyne.Resource
	fill []byte
	name string
}

func newTintedIcon(src fyne.Resource, c color.NRGBA) fyne.Resource {
	hex := fmt.Sprintf("%02x%02x%02x", c.R, c.G, c.B)
	return &tintedIcon{
		src:  src,
		fill: []byte(`fill="#` + hex + `" fill-opacity="1"`),
		// The name keys refyne's image caches, so each colour needs its own.
		name: "xfp-" + hex + "-" + strings.TrimSuffix(src.Name(), ".svg") + ".svg",
	}
}

func (t *tintedIcon) Name() string { return t.name }

func (t *tintedIcon) Content() []byte {
	return svgFill.ReplaceAll(t.src.Content(), t.fill)
}
