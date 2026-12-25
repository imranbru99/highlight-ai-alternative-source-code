package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // decoder
	"image/jpeg"
	"image/png"
	"net/http"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

const (
	maxPixels = 16_000_000
	maxEdge   = 12_000
	maxFile   = 5_800_000
)

// decoding takes memory, so only two pictures are worked on at a time
var darkroom = make(chan struct{}, 2)

const badPicture = platform.UserError("This file is not a picture that can be read. Use PNG, JPEG or GIF.")

// readPicture checks a file by its content and size before it decodes it. The result holds
// only pixels: camera, place, date and hidden texts of the file are gone.
func readPicture(b []byte) (*image.RGBA, bool, error) {
	kind := http.DetectContentType(b)
	if kind != "image/jpeg" && kind != "image/png" && kind != "image/gif" {
		return nil, false, badPicture
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, false, badPicture
	}
	if cfg.Width > maxEdge || cfg.Height > maxEdge || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, false, platform.UserError("This picture has too many points. The limit is 16 million, and 12,000 on one side.")
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, false, badPicture
	}
	box := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), src, box.Min, draw.Over)
	turn := 1
	if format == "jpeg" {
		turn = orientation(b)
	}
	return upright(out, turn), format == "jpeg", nil
}

// write encodes pixels as a new file. A photo stays a JPEG, everything else becomes a PNG.
func write(p *image.RGBA, photo bool) ([]byte, error) {
	var buf bytes.Buffer
	if photo {
		err := jpeg.Encode(&buf, p, &jpeg.Options{Quality: 90})
		return buf.Bytes(), err
	}
	err := png.Encode(&buf, p)
	return buf.Bytes(), err
}

// thumb is the small preview for lists.
func thumb(p *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, smaller(p, 640), &jpeg.Options{Quality: 84})
	return buf.Bytes(), err
}

// cutout copies a part of a picture, small enough for a model.
func cutout(p *image.RGBA, r image.Rectangle, side int) *image.RGBA {
	r = r.Intersect(p.Bounds())
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), p, r.Min, draw.Src)
	return smaller(out, side)
}

// smaller fits a picture into side by averaging.
func smaller(src *image.RGBA, side int) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	nw, nh := w, h
	if w >= h && w > side {
		nw, nh = side, max(1, h*side/w)
	} else if h > w && h > side {
		nw, nh = max(1, w*side/h), side
	}
	if nw == w && nh == h {
		return src
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0, y1 := y*h/nh, max(y*h/nh+1, (y+1)*h/nh)
		for x := range nw {
			x0, x1 := x*w/nw, max(x*w/nw+1, (x+1)*w/nw)
			var r, g, b, n int
			for yy := y0; yy < y1; yy++ {
				for i := src.PixOffset(x0, yy); i < src.PixOffset(x0, yy)+4*(x1-x0); i += 4 {
					r, g, b, n = r+int(src.Pix[i]), g+int(src.Pix[i+1]), b+int(src.Pix[i+2]), n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), 255})
		}
	}
	return out
}

// upright applies the orientation value of the camera.
func upright(p *image.RGBA, turn int) *image.RGBA {
	if turn < 2 || turn > 8 {
		return p
	}
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	nw, nh := w, h
	if turn >= 5 {
		nw, nh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch turn {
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
			out.SetRGBA(dx, dy, p.RGBAAt(x, y))
		}
	}
	return out
}

// orientation reads one number from the camera data of a JPEG file. 1 means upright.
func orientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		n := int(b[i+1])
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if n == 0xda || size < 2 || i+2+size > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+size]
		i += 2 + size
		if n != 0xe1 || len(seg) < 14 || string(seg[:6]) != "Exif\x00\x00" {
			continue
		}
		t := seg[6:]
		var o binary.ByteOrder = binary.BigEndian
		if t[0] == 'I' {
			o = binary.LittleEndian
		}
		at := int64(o.Uint32(t[4:]))
		if at < 8 || at+2 > int64(len(t)) {
			return 1
		}
		for k := range int64(o.Uint16(t[at:])) {
			e := at + 2 + k*12
			if e+12 > int64(len(t)) {
				return 1
			}
			if o.Uint16(t[e:]) == 0x0112 {
				return int(o.Uint16(t[e+8:]))
			}
		}
		return 1
	}
	return 1
}
