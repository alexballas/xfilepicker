package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/app"
	"github.com/alexballas/refyne/v2/container"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/widget"

	"github.com/alexballas/xfilepicker/dialog"
)

func main() {
	a := app.NewWithID("com.example.filesave")
	w := a.NewWindow("File Save Dialog Example")

	label := widget.NewLabel("No file saved yet")
	dialog.SetFFmpegPath("ffmpeg")

	saveFile := func(prefix string, writer fyne.URIWriteCloser, err error) {
		if err != nil {
			label.SetText(prefix + " Error: " + err.Error())
			return
		}
		if writer == nil {
			label.SetText(prefix + " Cancelled")
			return
		}

		content := []byte("Saved from xfilepicker example.\n")
		if _, writeErr := writer.Write(content); writeErr != nil {
			label.SetText(prefix + " Write Error: " + writeErr.Error())
			_ = writer.Close()
			return
		}

		uri := writer.URI()
		_ = writer.Close()
		label.SetText(prefix + " Saved to: " + uri.Path())
		fmt.Println(prefix, uri.Path())
	}

	btnShowSave := widget.NewButton("ShowFileSave", func() {
		dialog.ShowFileSave(func(writer fyne.URIWriteCloser, err error) {
			saveFile("ShowFileSave:", writer, err)
		}, w)
	})

	btnNewSave := widget.NewButton("NewFileSave (suggested name + cwd)", func() {
		// The constructors return dialog.Dialog; FileDialog has the rest.
		d := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
			saveFile("NewFileSave:", writer, err)
		}, w).(dialog.FileDialog)

		// "output" is selected when the dialog opens: typing replaces the
		// name and keeps ".txt".
		d.SetFileName("output.txt")
		if cwd, err := os.Getwd(); err == nil {
			if lister, lErr := storage.ListerForURI(storage.NewFileURI(cwd)); lErr == nil {
				d.SetLocation(lister)
			}
		}
		d.Show()
	})

	btnExport := widget.NewButton("Export Markdown (filter, labels, on closed)", func() {
		d := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
			saveFile("Export:", writer, err)
		}, w).(dialog.FileDialog)

		d.SetFileName("notes.md")
		d.SetFilter(storage.NewExtensionFileFilter([]string{".md", ".markdown"}))
		d.SetTitleText("Export Notes")
		d.SetConfirmText("Export")
		d.SetOnClosed(func() { fmt.Println("export dialog closed") })
		d.Show()
	})

	btnSaveNested := widget.NewButton("Save In Nested Path", func() {
		d := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
			saveFile("Nested Save:", writer, err)
		}, w).(dialog.FileDialog)

		// A folder relative to the current one; the field flags it while
		// that folder does not exist.
		d.SetFileName(filepath.Join("exports", "report.txt"))
		d.Show()
	})

	w.SetContent(container.NewVBox(
		widget.NewLabel("File save dialog examples:"),
		btnShowSave,
		btnNewSave,
		btnExport,
		btnSaveNested,
		label,
	))

	w.Resize(fyne.NewSize(640, 280))
	w.ShowAndRun()
}
