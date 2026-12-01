package dialog

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

// exifSegment builds an APP1 segment whose IFD0 holds only an orientation
// tag, in the given byte order.
func exifSegment(order binary.ByteOrder, orientation uint16) []byte {
	var tiff bytes.Buffer
	if order == binary.LittleEndian {
		tiff.WriteString("II")
	} else {
		tiff.WriteString("MM")
	}
	_ = binary.Write(&tiff, order, uint16(42))
	_ = binary.Write(&tiff, order, uint32(8)) // IFD0 right after the header
	_ = binary.Write(&tiff, order, uint16(1)) // one entry
	_ = binary.Write(&tiff, order, uint16(0x0112))
	_ = binary.Write(&tiff, order, uint16(3)) // SHORT
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, orientation)
	_ = binary.Write(&tiff, order, uint16(0)) // value padding
	_ = binary.Write(&tiff, order, uint32(0)) // no next IFD

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

// withEXIF inserts an APP1 segment right after the SOI marker of a JPEG.
func withEXIF(jpg, app1 []byte) []byte {
	out := append([]byte{}, jpg[:2]...)
	out = append(out, app1...)
	return append(out, jpg[2:]...)
}

func encodeTestJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEXIFOrientation_Parse(t *testing.T) {
	plain := encodeTestJPEG(t, image.NewGray(image.Rect(0, 0, 8, 8)))
	if got := exifOrientation(plain); got != 1 {
		t.Fatalf("no EXIF: orientation = %d, want 1", got)
	}
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for o := uint16(1); o <= 8; o++ {
			if got := exifOrientation(withEXIF(plain, exifSegment(order, o))); got != int(o) {
				t.Fatalf("%v orientation %d parsed as %d", order, o, got)
			}
		}
	}
	// Garbage is tolerated.
	for _, data := range [][]byte{nil, {0xFF}, {0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF}, []byte("not a jpeg")} {
		if got := exifOrientation(data); got != 1 {
			t.Fatalf("exifOrientation(%v) = %d, want 1", data, got)
		}
	}
	if got := exifOrientation(withEXIF(plain, exifSegment(binary.BigEndian, 42))); got != 1 {
		t.Fatalf("invalid orientation value parsed as %d", got)
	}
}

func TestApplyOrientation_AllEight(t *testing.T) {
	// A 3x2 image whose pixels are numbered row by row:
	//   1 2 3
	//   4 5 6
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range 6 {
		src.Set(i%3, i/3, color.RGBA{R: uint8(i + 1), A: 255})
	}
	want := map[int][]string{
		1: {"123", "456"},
		2: {"321", "654"},
		3: {"654", "321"},
		4: {"456", "123"},
		5: {"14", "25", "36"},
		6: {"41", "52", "63"},
		7: {"63", "52", "41"},
		8: {"36", "25", "14"},
	}
	for o, rows := range want {
		got := applyOrientation(src, o)
		var lines []string
		for y := range got.Bounds().Dy() {
			line := ""
			for x := range got.Bounds().Dx() {
				line += string(rune('0' + got.RGBAAt(x, y).R))
			}
			lines = append(lines, line)
		}
		if len(lines) != len(rows) {
			t.Fatalf("orientation %d: got %v, want %v", o, lines, rows)
		}
		for i := range rows {
			if lines[i] != rows[i] {
				t.Fatalf("orientation %d: got %v, want %v", o, lines, rows)
			}
		}
	}
}

func TestThumbnail_EXIFOrientation6RotatesClockwise(t *testing.T) {
	// A landscape photo stored sideways: left half red, right half blue.
	// Orientation 6 means "turn 90° clockwise", so the result is portrait
	// with red on top.
	src := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for y := range 32 {
		for x := range 64 {
			c := color.RGBA{R: 255, A: 255}
			if x >= 32 {
				c = color.RGBA{B: 255, A: 255}
			}
			src.Set(x, y, c)
		}
	}
	path := filepath.Join(t.TempDir(), "sideways.jpg")
	data := withEXIF(encodeTestJPEG(t, src), exifSegment(binary.BigEndian, 6))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	thumb, err := imageThumbnail(path, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if got := thumb.Bounds().Size(); got != image.Pt(32, 64) {
		t.Fatalf("size = %v, want 32x64", got)
	}
	top, bottom := thumb.RGBAAt(16, 8), thumb.RGBAAt(16, 56)
	if top.R < 200 || top.B > 60 || bottom.B < 200 || bottom.R > 60 {
		t.Fatalf("top = %v, bottom = %v; want red above blue", top, bottom)
	}
}
