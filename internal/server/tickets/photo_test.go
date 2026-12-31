package tickets

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"testing"
)

// sample is wider than high, with a red corner at the top left.
func sample(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{40, 90, 200, 255}
			if x < w/4 && y < h/4 {
				c = color.RGBA{230, 20, 20, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

// withEXIF adds an orientation and a GPS text to a JPEG.
func withEXIF(t *testing.T, m image.Image, orientation int, order binary.ByteOrder) []byte {
	t.Helper()
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, m, nil); err != nil {
		t.Fatal(err)
	}
	head := "MM"
	if order == binary.LittleEndian {
		head = "II"
	}
	tiff := append([]byte(head), make([]byte, 6+2+12+4)...)
	order.PutUint16(tiff[2:], 42)
	order.PutUint32(tiff[4:], 8)
	order.PutUint16(tiff[8:], 1)
	order.PutUint16(tiff[10:], 0x0112)
	order.PutUint16(tiff[12:], 3)
	order.PutUint32(tiff[14:], 1)
	order.PutUint16(tiff[18:], uint16(orientation))
	body := append([]byte("Exif\x00\x00"), append(tiff, "GPS 33.5731 N 7.5898 W"...)...)
	segment := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(segment[2:], uint16(len(body)+2))
	out := append([]byte{0xff, 0xd8}, append(segment, body...)...)
	return append(out, plain.Bytes()[2:]...)
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	m, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPhotoIsUprightAndAnonymous(t *testing.T) {
	// Where the red corner must be once the photo is upright.
	corners := map[int]string{
		1: "top left", 2: "top right", 3: "bottom right", 4: "bottom left",
		5: "top left", 6: "top right", 7: "bottom right", 8: "bottom left",
	}
	for orientation, want := range corners {
		for _, order := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
			out, err := cleanPhoto(withEXIF(t, sample(400, 200), orientation, order))
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(out, []byte("GPS")) || bytes.Contains(out, []byte("Exif")) {
				t.Fatal("the place where the photo was taken is still there")
			}
			m := decode(t, out)
			w, h := m.Bounds().Dx(), m.Bounds().Dy()
			if turned := orientation >= 5; turned != (h > w) {
				t.Errorf("orientation %d: %d x %d", orientation, w, h)
			}
			got := "none"
			for name, p := range map[string]image.Point{"top left": {5, 5}, "top right": {w - 5, 5}, "bottom left": {5, h - 5}, "bottom right": {w - 5, h - 5}} {
				if r, _, b, _ := m.At(p.X, p.Y).RGBA(); r > b {
					got = name
				}
			}
			if got != want {
				t.Errorf("orientation %d: red corner at the %s, want %s", orientation, got, want)
			}
		}
	}
}

func TestPhotoSize(t *testing.T) {
	out, err := cleanPhoto(withEXIF(t, sample(3200, 1000), 1, binary.BigEndian))
	if err != nil {
		t.Fatal(err)
	}
	if b := decode(t, out).Bounds(); b.Dx() != 1600 || b.Dy() != 500 {
		t.Errorf("got %v", b)
	}
	var transparent bytes.Buffer
	_ = png.Encode(&transparent, image.NewRGBA(image.Rect(0, 0, 10, 10)))
	out, err = cleanPhoto(transparent.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := decode(t, out).At(5, 5).RGBA(); r < 0xf000 {
		t.Error("a transparent image must become white, not black")
	}
}

// hugePNG is a tiny file that announces enormous dimensions.
func hugePNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1)))
	data := b.Bytes()
	binary.BigEndian.PutUint32(data[16:], 60000)
	binary.BigEndian.PutUint32(data[20:], 60000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

func TestBadPhotosAreRefused(t *testing.T) {
	good := withEXIF(t, sample(400, 200), 6, binary.BigEndian)
	for name, data := range map[string][]byte{
		"web page":       []byte("<html><script>alert(1)</script></html>"),
		"SVG":            []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`),
		"GIF":            []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"half a photo":   good[:200],
		"only the start": {0xff, 0xd8, 0xff},
		"huge picture":   hugePNG(),
	} {
		if _, err := cleanPhoto(data); !errors.Is(err, ErrPhotoInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := cleanPhoto(make([]byte, maxPhotoBytes+1)); !errors.Is(err, ErrPhotoTooLarge) {
		t.Errorf("too large: got %v", err)
	}
}

func TestBrokenMetadataNeverPanics(t *testing.T) {
	good := withEXIF(t, sample(40, 20), 6, binary.LittleEndian)
	for n := range min(len(good), 200) {
		exifOrientation(good[:n])
	}
	r := rand.New(rand.NewPCG(1, 1))
	for range 20000 {
		bad := bytes.Clone(good[:120])
		for range 1 + r.IntN(5) {
			bad[2+r.IntN(len(bad)-2)] = byte(r.Uint32())
		}
		exifOrientation(bad)
	}
}
