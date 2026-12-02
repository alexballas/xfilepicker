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

	// onOpen reports errors and cancels on the label, closes the readers and
	// hands their names to describe for the success message.
	onOpen := func(describe func(names []string) string) func([]fyne.URIReadCloser, error) {
		return func(readers []fyne.URIReadCloser, err error) {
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
			label.SetText(describe(names))
			fmt.Println("Selected:", names)
		}
	}

	btnMulti := widget.NewButton("Open Multiple Files", func() {
		dialog.ShowFileOpen(onOpen(func(names []string) string {
			return "Selected (Multi): " + strings.Join(names, ", ")
		}), w, true)
	})

	btnSingle := widget.NewButton("Open Single File", func() {
		dialog.ShowFileOpen(onOpen(func(names []string) string {
			return "Selected (Single): " + strings.Join(names, ", ")
		}), w, false)
	})

	btnSRT := widget.NewButton("Open SRT Files Only", func() {
		// NewFileOpen returns dialog.Dialog; assert FileDialog to configure
		// it before Show. The footer's chip can lift the filter (All Files).
		d := dialog.NewFileOpen(onOpen(func(names []string) string {
			return "Selected (SRT): " + strings.Join(names, ", ")
		}), w, false).(dialog.FileDialog) // Single select

		d.SetFilter(storage.NewExtensionFileFilter([]string{".srt"}))
		d.Show()
	})

	btnImport := widget.NewButton("Import Photos (filter + custom labels)", func() {
		d := dialog.NewFileOpen(onOpen(func(names []string) string {
			return fmt.Sprintf("Imported %d photos", len(names))
		}), w, true).(dialog.FileDialog)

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
