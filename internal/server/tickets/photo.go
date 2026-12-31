package tickets

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // accepted format
	"net/http"

	"golang.org/x/image/draw"
)

const (
	maxPhotoBytes = 5 << 20
	// maxPixels stops small files that unfold into gigabytes.
	maxPixels = 40_000_000
	maxSide   = 1600
)

// photoSlots bounds the memory used by photos sent at the same time.
var photoSlots = make(chan struct{}, 2)

// cleanPhoto returns a new JPEG made from the pixels alone. The original file,
// with its place, date, device and any hidden content, is not kept.
func cleanPhoto(data []byte) ([]byte, error) {
	if len(data) > maxPhotoBytes {
		return nil, ErrPhotoTooLarge
	}
	// The content decides, never the name or the type announced by the sender.
	if t := http.DetectContentType(data); t != "image/jpeg" && t != "image/png" {
		return nil, ErrPhotoInvalid
	}
	size, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width < 1 || size.Height < 1 || size.Width*size.Height > maxPixels {
		return nil, ErrPhotoInvalid
	}
	photoSlots <- struct{}{}
	defer func() { <-photoSlots }()
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrPhotoInvalid
	}
	// The orientation is in the metadata: apply it before they disappear.
	orientation := 1
	if format == "jpeg" {
		orientation = exifOrientation(data)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, upright(shrink(src), orientation), &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// shrink limits the longest side, on a white background for transparent images.
func shrink(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if longest := max(w, h); longest > maxSide {
		w, h = max(1, w*maxSide/longest), max(1, h*maxSide/longest)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

// upright applies an EXIF orientation, from 1 (nothing to do) to 8.
func upright(src *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	size := image.Rect(0, 0, w, h)
	if orientation >= 5 {
		size = image.Rect(0, 0, h, w)
	}
	dst := image.NewRGBA(size)
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return dst
}

// exifOrientation finds the orientation tag of a JPEG. It returns 1 for anything
// missing or strange.
func exifOrientation(data []byte) int {
	const normal = 1
	for i := 2; i+4 <= len(data) && data[i] == 0xff; {
		marker, size := data[i+1], int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xda || size < 2 || i+2+size > len(data) { // start of the pixels
			return normal
		}
		body := data[i+4 : i+2+size]
		i += 2 + size
		tiff, ok := bytes.CutPrefix(body, []byte("Exif\x00\x00"))
		if marker != 0xe1 || !ok || len(tiff) < 8 {
			continue
		}
		var order binary.ByteOrder = binary.BigEndian
		if string(tiff[:2]) == "II" {
			order = binary.LittleEndian
		}
		at := uint64(order.Uint32(tiff[4:]))
		if at+2 > uint64(len(tiff)) {
			return normal
		}
		count := uint64(order.Uint16(tiff[at:]))
		for n := range count {
			entry := at + 2 + 12*n
			if entry+12 > uint64(len(tiff)) {
				return normal
			}
			if order.Uint16(tiff[entry:]) == 0x0112 {
				if v := int(order.Uint16(tiff[entry+8:])); v >= 1 && v <= 8 {
					return v
				}
				return normal
			}
		}
		return normal
	}
	return normal
}
