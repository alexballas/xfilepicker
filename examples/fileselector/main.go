package main

import (
	"fmt"
	"strings"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/app"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/widget"

	"github.com/alexballas/xfilepicker/dialog"
)

func main() {
	a := app.NewWithID("com.example.multiselect")
	w := a.NewWindow("Multi-Select File Picker Example")

	// Example: Set custom FFmpeg path programmatically
	// This will also be saved to refyne preferences automatically
	dialog.SetFFmpegPath("ffmpeg")
	label := widget.NewLabel("No files selected")

	btnMulti := widget.NewButton("Open Multiple Files", func() {
		dialog.ShowFileOpen(func(readers []fyne.URIReadCloser, err error) {
			if err != nil {
				label.SetText("Error: " + err.Error())
				return
			}
			if readers == nil {
				label.SetText("Cancelled")
				return
			}

			var names []string
			for _, r := range readers {
				names = append(names, r.URI().Name())
				r.Close()
			}
			label.SetText("Selected (Multi): " + strings.Join(names, ", "))
			fmt.Println("Selected:", names)
		}, w, true)
	})

	btnSingle := widget.NewButton("Open Single File", func() {
		dialog.ShowFileOpen(func(readers []fyne.URIReadCloser, err error) {
			if err != nil {
				label.SetText("Error: " + err.Error())
				return
			}
			if readers == nil {
				label.SetText("Cancelled")
				return
			}

			if len(readers) > 0 {
				label.SetText("Selected (Single): " + readers[0].URI().Name())
				readers[0].Close()
			}
		}, w, false)
	})

	btnSRT := widget.NewButton("Open SRT Files Only", func() {
		// NewFileOpen returns dialog.Dialog; assert FileDialog to configure
		// it before Show. The footer's chip can lift the filter (All Files).
		d := dialog.NewFileOpen(func(readers []fyne.URIReadCloser, err error) {
			if err != nil {
				label.SetText("Error: " + err.Error())
				return
			}
			if readers == nil {
				label.SetText("Cancelled")
				return
			}

			if len(readers) > 0 {
				label.SetText("Selected (SRT): " + readers[0].URI().Name())
				readers[0].Close()
			}
		}, w, false).(dialog.FileDialog) // Single select

		d.SetFilter(storage.NewExtensionFileFilter([]string{".srt"}))
		d.Show()
	})

	btnImport := widget.NewButton("Import Photos (filter + custom labels)", func() {
		d := dialog.NewFileOpen(func(readers []fyne.URIReadCloser, err error) {
			if err != nil {
				label.SetText("Error: " + err.Error())
				return
			}
			if readers == nil {
				label.SetText("Cancelled")
				return
			}
			label.SetText(fmt.Sprintf("Imported %d photos", len(readers)))
			for _, r := range readers {
				r.Close()
			}
		}, w, true).(dialog.FileDialog)

		d.SetFilter(storage.NewExtensionFileFilter([]string{".jpg", ".jpeg", ".png", ".webp", ".gif"}))
		d.SetTitleText("Import Photos")
		d.SetConfirmText("Import")
		d.SetView(dialog.GridView)
		d.Show()
	})

	w.SetContent(container.NewVBox(
		widget.NewLabel("Click the buttons below to test different modes."),
		btnMulti,
		btnSingle,
		btnSRT,
		btnImport,
		label,
	))

	w.Resize(fyne.NewSize(400, 300))
	w.ShowAndRun()
}
