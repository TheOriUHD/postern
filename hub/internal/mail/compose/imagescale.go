package compose

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"postern/hub/internal/mail/compose/mimebuild"
)

// Inline pictures are downscaled at send (COMPOSE-HTML.md §3): an upload
// shown with width="W" whose pixel width is more than 2 × W is scaled to
// 2 × W. JPEG stays JPEG (quality 85), PNG stays PNG; anything else (GIF
// animations included) is sent as it is.

// maxScalePixels bounds the pictures decoded for scaling (about 50
// megapixels); larger ones are sent as they are.
const maxScalePixels = 50_000_000

// imgWidthsByCID returns the largest width="W" each cid: picture is shown at
// in h (pictures shown anywhere without a width are left out: they may be
// shown at their actual size).
func imgWidthsByCID(h string) map[string]int {
	out := map[string]int{}
	unsized := map[string]bool{}
	z := xhtml.NewTokenizer(strings.NewReader(h))
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			break
		}
		if tt != xhtml.StartTagToken && tt != xhtml.SelfClosingTagToken {
			continue
		}
		tok := z.Token()
		if tok.Data != "img" {
			continue
		}
		var src, width string
		for _, a := range tok.Attr {
			switch a.Key {
			case "src":
				src = strings.TrimSpace(a.Val)
			case "width":
				width = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(a.Val), "px"))
			}
		}
		if len(src) < 5 || !strings.EqualFold(src[:4], "cid:") {
			continue
		}
		cid := src[4:]
		w, err := strconv.Atoi(width)
		if err != nil || w <= 0 {
			unsized[cid] = true
			continue
		}
		if w > out[cid] {
			out[cid] = w
		}
	}
	for cid := range unsized {
		delete(out, cid)
	}
	return out
}

// downscaleInline scales the inline parts listed in uploadCIDs (the draft's
// own uploads) that h shows much smaller than their size.
func downscaleInline(parts []mimebuild.Part, h string, uploadCIDs map[string]bool) {
	widths := imgWidthsByCID(h)
	for i := range parts {
		p := &parts[i]
		w, ok := widths[p.ContentID]
		if !ok || !uploadCIDs[p.ContentID] {
			continue
		}
		if data, changed := downscaleImage(p.Data, 2*w); changed {
			p.Data = data
		}
	}
}

// downscaleImage returns data scaled to maxWidth pixels wide (aspect kept)
// when it is a JPEG or PNG wider than that; otherwise data unchanged.
func downscaleImage(data []byte, maxWidth int) ([]byte, bool) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || maxWidth <= 0 {
		return data, false
	}
	orient := 1
	if format == "jpeg" {
		orient = jpegOrientation(data)
	}
	w, h := cfg.Width, cfg.Height
	if orient >= 5 { // rotated a quarter turn: shown with width and height swapped
		w, h = h, w
	}
	if w <= maxWidth || h <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxScalePixels {
		return data, false
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, false
	}
	rgba := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)
	rgba = orientRGBA(rgba, orient)
	th := int((int64(h)*int64(maxWidth) + int64(w)/2) / int64(w))
	if th < 1 {
		th = 1
	}
	dst := boxScale(rgba, maxWidth, th)
	var buf bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, dst)
	}
	if err != nil {
		return data, false
	}
	return buf.Bytes(), true
}

// boxScale downscales src to tw × th by averaging the source pixels each
// target pixel covers (premultiplied RGBA, so transparency blends right).
func boxScale(src *image.RGBA, tw, th int) *image.RGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	// Source column range of each target column.
	x0s, x1s := make([]int, tw), make([]int, tw)
	for x := 0; x < tw; x++ {
		x0s[x] = x * sw / tw
		x1s[x] = (x + 1) * sw / tw
		if x1s[x] <= x0s[x] {
			x1s[x] = x0s[x] + 1
		}
	}
	sums := make([]uint64, tw*4)
	for y := 0; y < th; y++ {
		y0, y1 := y*sh/th, (y+1)*sh/th
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for i := range sums {
			sums[i] = 0
		}
		for sy := y0; sy < y1; sy++ {
			row := src.Pix[sy*src.Stride : sy*src.Stride+sw*4]
			for x := 0; x < tw; x++ {
				s := sums[x*4 : x*4+4]
				for sx := x0s[x]; sx < x1s[x]; sx++ {
					p := row[sx*4 : sx*4+4]
					s[0] += uint64(p[0])
					s[1] += uint64(p[1])
					s[2] += uint64(p[2])
					s[3] += uint64(p[3])
				}
			}
		}
		drow := dst.Pix[y*dst.Stride:]
		for x := 0; x < tw; x++ {
			n := uint64((x1s[x] - x0s[x]) * (y1 - y0))
			for c := 0; c < 4; c++ {
				drow[x*4+c] = uint8((sums[x*4+c] + n/2) / n)
			}
		}
	}
	return dst
}

// orientRGBA applies an EXIF orientation (2–8) so the pixels stand the way
// the picture is shown; the re-encoded JPEG carries no EXIF.
func orientRGBA(src *image.RGBA, orient int) *image.RGBA {
	if orient < 2 || orient > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if orient >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orient {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			copy(dst.Pix[dy*dst.Stride+dx*4:dy*dst.Stride+dx*4+4], src.Pix[y*src.Stride+x*4:y*src.Stride+x*4+4])
		}
	}
	return dst
}

// jpegOrientation reads the EXIF orientation of a JPEG (1 when absent).
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // start of scan / end of image
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		if size < 2 || i+2+size > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	ifd := int(bo.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 1
	}
	n := int(bo.Uint16(tiff[ifd:]))
	for k := 0; k < n; k++ {
		e := ifd + 2 + k*12
		if e+12 > len(tiff) {
			return 1
		}
		if bo.Uint16(tiff[e:]) == 0x0112 {
			if v := int(bo.Uint16(tiff[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
