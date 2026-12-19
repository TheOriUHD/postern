package sigimage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A scan: light grey paper with a dark blue stroke in the middle.
func paperScan(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{225, 222, 218, 255})
		}
	}
	for x := w / 4; x < 3*w/4; x++ {
		for y := h/2 - 3; y < h/2+3; y++ {
			img.Set(x, y, color.RGBA{20, 30, 90, 255})
		}
	}
	return img
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestHandwritingLosesPaperAndMargins(t *testing.T) {
	res, err := Prepare(encodePNG(t, paperScan(1600, 800)), Handwriting)
	if err != nil {
		t.Fatal(err)
	}
	if res.ContentType != "image/png" {
		t.Fatalf("content type %q", res.ContentType)
	}
	img := decode(t, res.Data)
	b := img.Bounds()
	// Trimmed to the stroke (800×6 at 1600 wide) plus margin and halo, then
	// scaled to at most 600 wide.
	if b.Dx() > 600 || b.Dy() > 40 {
		t.Errorf("not trimmed/scaled: %v", b)
	}
	if res.Width > 300 || res.Height > 150 || res.Width < 250 {
		t.Errorf("display size %dx%d", res.Width, res.Height)
	}
	// Corners are transparent; the middle is dark ink.
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Errorf("corner alpha %d, want transparent", a)
	}
	r, g, bl, a := img.At(b.Dx()/2, b.Dy()/2).RGBA()
	if a>>8 < 240 || r>>8 > 60 || g>>8 > 70 || bl>>8 < 60 {
		t.Errorf("ink pixel %d %d %d %d", r>>8, g>>8, bl>>8, a>>8)
	}
	// The halo: just outside the stroke, a light (white) half-transparent edge.
	found := false
	for y := 0; y < b.Dy()/2; y++ {
		r, g, bl, a := img.At(b.Dx()/2, y).RGBA()
		if a>>8 > 60 && a>>8 < 240 && r>>8 > 200 && g>>8 > 200 && bl>>8 > 200 {
			found = true
		}
	}
	if !found {
		t.Error("no white halo above the stroke")
	}
}

func TestHandwritingFromTransparentCanvas(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	for x := 100; x < 300; x++ {
		img.Set(x, 100, color.NRGBA{0, 0, 0, 255})
		img.Set(x, 101, color.NRGBA{0, 0, 0, 255})
	}
	res, err := Prepare(encodePNG(t, img), Handwriting)
	if err != nil {
		t.Fatal(err)
	}
	if b := decode(t, res.Data).Bounds(); b.Dx() > 230 || b.Dy() > 30 {
		t.Errorf("not trimmed: %v", b)
	}
}

func TestEmptyDrawing(t *testing.T) {
	blank := image.NewNRGBA(image.Rect(0, 0, 300, 100))
	if _, err := Prepare(encodePNG(t, blank), Handwriting); !errors.Is(err, ErrEmpty) {
		t.Errorf("blank canvas: %v", err)
	}
	white := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for i := range white.Pix {
		white.Pix[i] = 0xff
	}
	if _, err := Prepare(encodePNG(t, white), Handwriting); !errors.Is(err, ErrEmpty) {
		t.Errorf("white page: %v", err)
	}
}

func TestPictureKeptScaledAndStripped(t *testing.T) {
	// A JPEG photo with an EXIF-like APP1 segment carrying a GPS marker.
	photo := image.NewRGBA(image.Rect(0, 0, 2000, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 2000; x++ {
			n := uint32(x*7919+y*104729) * 2654435761 // noise: photos don't compress like gradients
			photo.Set(x, y, color.RGBA{uint8(x) ^ uint8(n>>24), uint8(y) ^ uint8(n>>16), 128, 255})
		}
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, photo, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	raw := jb.Bytes()
	exif := append([]byte{0xFF, 0xE1, 0x00, 0x16}, []byte("Exif\x00\x00GPSLatitude!!")...)
	withExif := append(append(append([]byte{}, raw[:2]...), exif...), raw[2:]...)
	if _, _, err := image.Decode(bytes.NewReader(withExif)); err != nil {
		t.Fatalf("test jpeg: %v", err)
	}
	res, err := Prepare(withExif, Picture)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(res.Data, []byte("GPSLatitude")) || bytes.Contains(res.Data, []byte("Exif")) {
		t.Error("metadata kept")
	}
	b := decode(t, res.Data).Bounds()
	if b.Dx() != 800 || b.Dy() != 400 { // 2× the display size
		t.Errorf("not scaled: %v", b)
	}
	if res.Width != 400 || res.Height != 200 {
		t.Errorf("display %dx%d, want 400x200", res.Width, res.Height)
	}
	if res.ContentType != "image/jpeg" && res.ContentType != "image/png" {
		t.Errorf("photo as %s", res.ContentType)
	}
}

func TestSmallLogoKeepsItsSize(t *testing.T) {
	logo := image.NewNRGBA(image.Rect(0, 0, 120, 40))
	for i := 3; i < len(logo.Pix); i += 4 {
		logo.Pix[i] = 0x80 // half transparent
	}
	res, err := Prepare(encodePNG(t, logo), Picture)
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 120 || res.Height != 40 || res.ContentType != "image/png" {
		t.Errorf("%+v", res)
	}
}

func TestRejectsNonImagesAndBombs(t *testing.T) {
	if _, err := Prepare([]byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), Picture); !errors.Is(err, ErrFormat) {
		t.Errorf("svg: %v", err)
	}
	// A PNG header claiming 100000×100000 pixels.
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1)))
	data := b.Bytes()
	// IHDR width/height at bytes 16..24.
	copy(data[16:24], []byte{0, 1, 0x86, 0xA0, 0, 1, 0x86, 0xA0})
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	if _, err := Prepare(data, Picture); !errors.Is(err, ErrTooLarge) {
		t.Errorf("bomb: %v", err)
	}
}
