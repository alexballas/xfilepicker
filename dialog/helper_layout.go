package dialog

import (
	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/theme"
)

// gridNameLines is how many lines a grid cell gives its name.
const gridNameLines = 2

func calculateItemSizeWithZoom(view ViewLayout, zoom float32) fyne.Size {
	pad := theme.Padding()
	if view == GridView {
		iconSize := float32(fileIconSize) * zoom
		cellWidth := float32(fileIconCellWidth) * zoom
		// Icon, then a label tall enough for the wrapped name (its MinSize
		// includes the label's inner padding), each with padding around it.
		return fyne.NewSize(cellWidth, pad+iconSize+pad+gridLabelHeight()+pad)
	}

	// List rows fit the icon or one line of text, whichever is taller, with
	// padding above and below so a selection never touches the text.
	iconSize := float32(fileInlineIconSize) * zoom
	return fyne.NewSize(0, fyne.Max(iconSize, textLineHeight())+pad*2)
}

// textLineHeight is the height of one line of body text.
func textLineHeight() float32 {
	s, _ := fyne.CurrentApp().Driver().RenderedTextSize("Ag", theme.TextSize(), fyne.TextStyle{}, nil)
	return s.Height
}

// gridLabelHeight is the MinSize height of a label showing gridNameLines
// lines of body text: the lines plus the label's inner padding.
func gridLabelHeight() float32 {
	return textLineHeight()*gridNameLines + theme.InnerPadding()*2
}
