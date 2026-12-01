package dialog

import (
	"encoding/binary"
	"image"
	"io"
)

// maxEXIFScan bounds how much of a JPEG is read to find its EXIF block. APP1
// segments are at most 64KB and come before the image data, normally right
// after the SOI marker (or a JFIF APP0 segment).
const maxEXIFScan = 128 << 10

// jpegOrientation returns the EXIF orientation (1-8) of the JPEG read from r,
// or 1 (upright) when it has none or the metadata cannot be parsed.
func jpegOrientation(r io.Reader) int {
	data, err := io.ReadAll(io.LimitReader(r, maxEXIFScan))
	if err != nil {
		return 1
	}
	return exifOrientation(data)
}

// exifOrientation walks the JPEG markers in data looking for an EXIF APP1
// segment and returns its orientation tag, or 1.
func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		switch {
		case marker == 0xFF: // fill byte before a marker
			i++
			continue
		case marker == 0x01 || marker >= 0xD0 && marker <= 0xD8: // markers without a length
			i += 2
			continue
		case marker == 0xDA || marker == 0xD9: // image data or end: no metadata follows
			return 1
		}
		end := i + 2 + int(binary.BigEndian.Uint16(data[i+2:]))
		if end <= i+4 || end > len(data) {
			return 1
		}
		if marker == 0xE1 {
			if o := tiffOrientation(data[i+4 : end]); o != 0 {
				return o
			}
		}
		i = end
	}
	return 1
}

// tiffOrientation reads tag 0x0112 from IFD0 of an APP1 "Exif" payload. It
// returns 0 when the payload is not EXIF or has no valid orientation.
func tiffOrientation(seg []byte) int {
	const header = "Exif\x00\x00"
	if len(seg) < len(header)+8 || string(seg[:len(header)]) != header {
		return 0
	}
	t := seg[len(header):]
	var order binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	if order.Uint16(t[2:]) != 42 {
		return 0
	}
	ifd := int(order.Uint32(t[4:]))
	if ifd < 8 || ifd+2 > len(t) {
		return 0
	}
	count := int(order.Uint16(t[ifd:]))
	for k := range count {
		e := ifd + 2 + k*12
		if e+12 > len(t) {
			return 0
		}
		if order.Uint16(t[e:]) != 0x0112 {
			continue
		}
		const typeShort = 3
		if order.Uint16(t[e+2:]) != typeShort {
			return 0
		}
		if v := int(order.Uint16(t[e+8:])); v >= 1 && v <= 8 {
			return v
		}
		return 0
	}
	return 0
}

// applyOrientation returns src turned upright according to an EXIF
// orientation value. Orientations 5-8 swap width and height.
func applyOrientation(src *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			// (sx, sy) is the source pixel shown at (x, y) once upright.
			var sx, sy int
			switch orientation {
			case 2: // mirrored horizontally
				sx, sy = w-1-x, y
			case 3: // rotated 180°
				sx, sy = w-1-x, h-1-y
			case 4: // mirrored vertically
				sx, sy = x, h-1-y
			case 5: // mirrored along the main diagonal
				sx, sy = y, x
			case 6: // needs a 90° clockwise turn
				sx, sy = y, h-1-x
			case 7: // mirrored along the anti-diagonal
				sx, sy = w-1-y, h-1-x
			case 8: // needs a 90° counter-clockwise turn
				sx, sy = w-1-y, x
			}
			s := src.PixOffset(b.Min.X+sx, b.Min.Y+sy)
			d := dst.PixOffset(x, y)
			copy(dst.Pix[d:d+4], src.Pix[s:s+4])
		}
	}
	return dst
}
