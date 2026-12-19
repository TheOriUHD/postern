// Package sigimage prepares pictures for signatures: a logo or photo, or a
// handwritten signature (drawn in an app, or a scan/photo of one on paper).
//
// Every picture is decoded and encoded again, which drops metadata (EXIF,
// GPS, colour profiles, comments) and anything hidden after the image data,
// and it is scaled down to a sensible size for mail.
//
// A handwritten signature additionally loses its paper: the background
// becomes transparent ("colour to alpha" against the paper colour), the
// margins are trimmed, and the ink gets a thin white edge so it stays
// readable when a mail app shows the message on a dark background. Dark ink
// stays dark on white mail.
package sigimage

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"sort"

	_ "image/gif" // decoder
)

// Kind is what the picture is.
type Kind string

const (
	// Picture is a logo, photo or banner: kept as it is, only scaled down.
	Picture Kind = "picture"
	// Handwriting is a signature: transparent background, trimmed, with a halo.
	Handwriting Kind = "handwriting"
)

// Limits.
const (
	// MaxInputPixels guards against decompression bombs (a tiny file that
	// decodes to a huge bitmap).
	MaxInputPixels = 40_000_000
	// MaxOutputBytes is the most a prepared picture may weigh.
	MaxOutputBytes = 1 << 20

	pictureMaxDisplayW = 400
	pictureMaxDisplayH = 300
	handMaxDisplayW    = 300
	handMaxDisplayH    = 150
)

// Errors (shown to the user by the caller).
var (
	ErrFormat   = errors.New("sigimage: unsupported format")
	ErrTooLarge = errors.New("sigimage: picture too large")
	ErrEmpty    = errors.New("sigimage: nothing drawn")
)

// Result is a prepared picture.
type Result struct {
	Data        []byte
	ContentType string // image/png or image/jpeg
	// Width and Height are the size to show it at in mail (CSS pixels). The
	// bitmap itself may be up to twice as large, for sharp high-DPI screens.
	Width, Height int
}

// Prepare decodes, cleans and re-encodes a picture.
func Prepare(data []byte, kind Kind) (*Result, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrFormat
	}
	if format != "png" && format != "jpeg" && format != "gif" {
		return nil, ErrFormat
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxInputPixels {
		return nil, ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrFormat
	}
	img := toNRGBA(src)

	maxW, maxH := pictureMaxDisplayW, pictureMaxDisplayH
	if kind == Handwriting {
		maxW, maxH = handMaxDisplayW, handMaxDisplayH
		img = removePaper(img)
		var ok bool
		img, ok = trim(img, 8)
		if !ok {
			return nil, ErrEmpty
		}
	}
	// Stored at up to 2× the display size (sharp on high-DPI screens).
	img = fit(img, 2*maxW, 2*maxH)
	if kind == Handwriting {
		img = halo(img, 2)
	}
	w, h := displaySize(img.Bounds().Dx(), img.Bounds().Dy(), maxW, maxH)

	out, ct, err := encode(img, kind == Handwriting || format != "jpeg")
	if err != nil {
		return nil, err
	}
	if len(out) > MaxOutputBytes {
		return nil, ErrTooLarge
	}
	return &Result{Data: out, ContentType: ct, Width: w, Height: h}, nil
}

// displaySize: as large as the bitmap, at most the display box, aspect kept.
func displaySize(w, h, maxW, maxH int) (int, int) {
	scale := math.Min(1, math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h)))
	dw := int(math.Round(float64(w) * scale))
	dh := int(math.Round(float64(h) * scale))
	return max(dw, 1), max(dh, 1)
}

func toNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func opaque(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xff {
			return false
		}
	}
	return true
}

// encode writes PNG (transparency, line art, wanted) or JPEG (opaque photos
// and the smaller of the two when a PNG would be large).
func encode(img *image.NRGBA, preferPNG bool) ([]byte, string, error) {
	var pb bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&pb, img); err != nil {
		return nil, "", err
	}
	if !opaque(img) || (preferPNG && pb.Len() <= 300<<10) {
		return pb.Bytes(), "image/png", nil
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, img, &jpeg.Options{Quality: 86}); err != nil {
		return nil, "", err
	}
	if jb.Len() < pb.Len() || !preferPNG && jb.Len() < pb.Len()*2 {
		return jb.Bytes(), "image/jpeg", nil
	}
	return pb.Bytes(), "image/png", nil
}

// removePaper turns the paper (white, or the light grey of a photo of a
// sheet) transparent and keeps the ink with its colour. Pixels that are
// already transparent (a drawing from an app) stay so.
func removePaper(img *image.NRGBA) *image.NRGBA {
	// Composite over white first: a drawing on a transparent canvas and a
	// scan on white then look the same.
	pix := img.Pix
	lum := make([]uint8, 0, len(pix)/4)
	for i := 0; i < len(pix); i += 4 {
		a := uint32(pix[i+3])
		for c := 0; c < 3; c++ {
			pix[i+c] = uint8((uint32(pix[i+c])*a + 255*(255-a) + 127) / 255)
		}
		pix[i+3] = 255
		lum = append(lum, luma(pix[i], pix[i+1], pix[i+2]))
	}
	// The paper level: the 75th percentile of brightness (most of a
	// signature image is paper). Stretch so the paper becomes pure white.
	paper := percentile(lum, 0.75)
	if paper < 96 {
		paper = 96 // a dark photo: keep some contrast rather than blowing up noise
	}
	gain := 255.0 / float64(paper)
	for i := 0; i < len(pix); i += 4 {
		for c := 0; c < 3; c++ {
			pix[i+c] = clamp8(float64(pix[i+c]) * gain)
		}
		r, g, b := float64(pix[i]), float64(pix[i+1]), float64(pix[i+2])
		// Colour to alpha against white: the least alpha that explains
		// the pixel as ink of some colour over white paper.
		a := math.Max((255-r)/255, math.Max((255-g)/255, (255-b)/255))
		// Paper texture and scanner noise go; faint strokes get firmer.
		const lo, hi = 0.14, 0.55
		na := (a - lo) / (hi - lo)
		if na <= 0 {
			pix[i], pix[i+1], pix[i+2], pix[i+3] = 0, 0, 0, 0
			continue
		}
		if na > 1 {
			na = 1
		}
		// The ink colour that, at alpha a over white, gives this pixel.
		inkR := 255 - (255-r)/a
		inkG := 255 - (255-g)/a
		inkB := 255 - (255-b)/a
		pix[i], pix[i+1], pix[i+2] = clamp8(inkR), clamp8(inkG), clamp8(inkB)
		pix[i+3] = clamp8(na * 255)
	}
	return img
}

func luma(r, g, b uint8) uint8 {
	return uint8((299*uint32(r) + 587*uint32(g) + 114*uint32(b)) / 1000)
}

func percentile(v []uint8, p float64) uint8 {
	if len(v) == 0 {
		return 255
	}
	s := append([]uint8(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[int(float64(len(s)-1)*p)]
}

func clamp8(v float64) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v + 0.5)
}

// trim crops to the visible pixels plus a margin; false when nothing is visible.
func trim(img *image.NRGBA, margin int) (*image.NRGBA, bool) {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, -1, -1
	for y := 0; y < b.Dy(); y++ {
		row := img.Pix[y*img.Stride:]
		for x := 0; x < b.Dx(); x++ {
			if row[x*4+3] > 24 {
				minX, maxX = min(minX, x), max(maxX, x)
				minY, maxY = min(minY, y), max(maxY, y)
			}
		}
	}
	if maxX < 0 {
		return nil, false
	}
	r := image.Rect(minX-margin, minY-margin, maxX+1+margin, maxY+1+margin)
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out, true
}

// fit scales down (never up) to fit maxW×maxH, averaging the source pixels
// each output pixel covers (in premultiplied alpha, so edges don't darken).
func fit(img *image.NRGBA, maxW, maxH int) *image.NRGBA {
	sw, sh := img.Bounds().Dx(), img.Bounds().Dy()
	scale := math.Min(float64(maxW)/float64(sw), float64(maxH)/float64(sh))
	if scale >= 1 {
		return img
	}
	dw := max(int(math.Round(float64(sw)*scale)), 1)
	dh := max(int(math.Round(float64(sh)*scale)), 1)
	out := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0 := y * sh / dh
		y1 := max((y+1)*sh/dh, y0+1)
		for x := 0; x < dw; x++ {
			x0 := x * sw / dw
			x1 := max((x+1)*sw/dw, x0+1)
			var r, g, b, a, n float64
			for yy := y0; yy < y1; yy++ {
				p := img.Pix[yy*img.Stride+x0*4:]
				for xx := 0; xx < x1-x0; xx++ {
					pa := float64(p[xx*4+3])
					r += float64(p[xx*4]) * pa
					g += float64(p[xx*4+1]) * pa
					b += float64(p[xx*4+2]) * pa
					a += pa
					n++
				}
			}
			o := out.Pix[y*out.Stride+x*4:]
			if a > 0 {
				o[0], o[1], o[2] = clamp8(r/a), clamp8(g/a), clamp8(b/a)
			}
			o[3] = clamp8(a / n)
		}
	}
	return out
}

// halo puts a soft white edge of the given radius under the ink: invisible
// on white mail, and it keeps dark ink readable on a dark background.
func halo(img *image.NRGBA, radius int) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	// The halo's alpha: the strongest ink alpha nearby.
	ha := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var m uint8
			for dy := -radius; dy <= radius; dy++ {
				yy := y + dy
				if yy < 0 || yy >= h {
					continue
				}
				for dx := -radius; dx <= radius; dx++ {
					xx := x + dx
					if xx < 0 || xx >= w || dx*dx+dy*dy > radius*radius+1 {
						continue
					}
					if v := img.Pix[yy*img.Stride+xx*4+3]; v > m {
						m = v
					}
				}
			}
			ha[y*w+x] = float64(m) / 255 * 0.85
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := img.Pix[y*img.Stride+x*4:]
			o := out.Pix[y*out.Stride+x*4:]
			ia := float64(p[3]) / 255
			bg := ha[y*w+x]
			// ink over white halo
			oa := ia + bg*(1-ia)
			if oa <= 0 {
				continue
			}
			for c := 0; c < 3; c++ {
				o[c] = clamp8((float64(p[c])*ia + 255*bg*(1-ia)) / oa)
			}
			o[3] = clamp8(oa * 255)
		}
	}
	return out
}
