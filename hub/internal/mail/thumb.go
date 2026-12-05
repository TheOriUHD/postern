package mail

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"
)

// Thumbnails of image attachments (W-028): GET /api/v1/attachments/{id}?thumb=<px>
// answers a reduced copy whose longer side is at most the next allowed size
// at or above px. It is decoded and scaled here with the standard library,
// kept next to the message (sealed like the body) and answered from there
// afterwards. The original is answered instead when the attachment is not a
// PNG, JPEG or GIF, is already that small, is too large to decode safely, or
// does not decode.

// thumbSizes are the sizes a thumbnail can have (longer side, pixels).
var thumbSizes = []int{64, 128, 256, 512, 1024}

const (
	thumbMaxSource = 25 << 20 // bytes of a source image decoded at all
	thumbMaxPixels = 16e6     // width × height decoded at all (the decoded image must fit a phone's memory)
)

// thumbSize maps a requested size to an allowed one; ok is false for a value
// that is not a positive number.
func thumbSize(v string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return 0, false
	}
	for _, s := range thumbSizes {
		if n <= s {
			return s, true
		}
	}
	return thumbSizes[len(thumbSizes)-1], true
}

func thumbBlob(part, px int) string { return fmt.Sprintf("thumb%d_%d", part, px) }

// thumbnail returns the thumbnail of an attachment and its content type, or
// ok = false when the original should be answered.
func (s *Service) thumbnail(ctx context.Context, userID, attachmentID string, src []byte, ctype string, px int) (out []byte, outType string, ok bool) {
	switch ctype {
	case "image/png", "image/jpeg", "image/jpg", "image/gif":
	default:
		return nil, "", false
	}
	var msgID string
	var part int
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT message_id, part FROM mail_attachments WHERE id = ? AND user_id = ?`,
		attachmentID, userID).Scan(&msgID, &part); err != nil {
		return nil, "", false
	}
	kind := thumbBlob(part, px)
	if b, err := s.readBlob(ctx, userID, msgID, kind); err == nil && len(b) > 0 {
		return b, sniffThumbType(b), true
	}
	out, outType, ok = makeThumbnail(src, px)
	if !ok {
		return nil, "", false
	}
	if err := s.writeBlob(ctx, userID, msgID, kind, out); err != nil {
		s.log.Debug("keep thumbnail", "attachment", attachmentID, "err", err)
	}
	return out, outType, true
}

func sniffThumbType(b []byte) string {
	if bytes.HasPrefix(b, []byte("\x89PNG")) {
		return "image/png"
	}
	return "image/jpeg"
}

// makeThumbnail scales src so its longer side is px. ok is false when the
// original should be used instead.
func makeThumbnail(src []byte, px int) (out []byte, outType string, ok bool) {
	defer func() {
		if r := recover(); r != nil { // a decoder bug on hostile input
			out, outType, ok = nil, "", false
		}
	}()
	if len(src) == 0 || len(src) > thumbMaxSource {
		return nil, "", false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || float64(cfg.Width)*float64(cfg.Height) > thumbMaxPixels {
		return nil, "", false
	}
	if cfg.Width <= px && cfg.Height <= px {
		return nil, "", false // already small: the original is the thumbnail
	}
	var img image.Image
	switch format {
	case "png":
		img, err = png.Decode(bytes.NewReader(src))
	case "jpeg":
		img, err = jpeg.Decode(bytes.NewReader(src))
	case "gif":
		img, err = gif.Decode(bytes.NewReader(src)) // first frame
	default:
		return nil, "", false
	}
	if err != nil {
		return nil, "", false
	}
	w, h := cfg.Width, cfg.Height
	tw, th := px, px
	if w >= h {
		th = max(1, h*px/w)
	} else {
		tw = max(1, w*px/h)
	}
	dst := scaleArea(img, tw, th)
	var buf bytes.Buffer
	if format == "jpeg" {
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}); err != nil {
			return nil, "", false
		}
		return buf.Bytes(), "image/jpeg", true
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, dst); err != nil {
		return nil, "", false
	}
	return buf.Bytes(), "image/png", true
}

// scaleArea shrinks img to tw×th by averaging the source pixels that fall
// into each target pixel (good quality for reductions, no dependencies). It
// reads the decoded image in place: no second full-size copy.
func scaleArea(img image.Image, tw, th int) *image.NRGBA {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
	for y := 0; y < th; y++ {
		y0, y1 := y*sh/th, max((y+1)*sh/th, y*sh/th+1)
		for x := 0; x < tw; x++ {
			x0, x1 := x*sw/tw, max((x+1)*sw/tw, x*sw/tw+1)
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1 && sy < sh; sy++ {
				for sx := x0; sx < x1 && sx < sw; sx++ {
					pr, pg, pb, pa := img.At(b.Min.X+sx, b.Min.Y+sy).RGBA() // premultiplied, 16 bit
					r, g, bl, a = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa)
					n++
				}
			}
			var c color.NRGBA
			if a > 0 {
				c = color.NRGBA{R: uint8(r * 0xff / a), G: uint8(g * 0xff / a), B: uint8(bl * 0xff / a), A: uint8(a / n >> 8)}
			}
			dst.SetNRGBA(x, y, c)
		}
	}
	return dst
}
