package claude

// Character portraits from Seedream are often large PNGs (several MB, 2K-4K). Claude takes at most
// 5 MB per image and reads nothing finer than about 1568 px on the long side, so a larger portrait
// is scaled down and sent as a JPEG instead of being refused.

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"

	_ "image/gif" // decoders for image.Decode
	_ "image/png"
)

const (
	// imageMaxSide is the longest side Claude reads at full detail.
	imageMaxSide = 1568
	// imageSendMax keeps an image well under the 5 MB limit once base64-encoded.
	imageSendMax = 3_500_000
)

// fitImage returns the image as sent to Claude: unchanged when it is small enough, else scaled
// down (box filter) and re-encoded as JPEG. An image it cannot decode (webp) is returned unchanged.
func fitImage(data []byte, mime string) ([]byte, string) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return data, mime
	}
	long := max(cfg.Width, cfg.Height)
	if len(data) <= imageSendMax && long <= imageMaxSide {
		return data, mime
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, mime
	}
	k := 1
	for long/k > imageMaxSide {
		k++
	}
	out := boxDownscale(src, k)
	var buf bytes.Buffer
	if jpeg.Encode(&buf, out, &jpeg.Options{Quality: 90}) != nil {
		return data, mime
	}
	return buf.Bytes(), "image/jpeg"
}

// boxDownscale shrinks src by an integer factor k, averaging each k×k block (k = 1 copies it).
func boxDownscale(src image.Image, k int) *image.RGBA {
	b := src.Bounds()
	w, h := max(1, b.Dx()/k), max(1, b.Dy()/k)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, bl, a, n uint32
			for dy := 0; dy < k; dy++ {
				for dx := 0; dx < k; dx++ {
					px, py := b.Min.X+x*k+dx, b.Min.Y+y*k+dy
					if px >= b.Max.X || py >= b.Max.Y {
						continue
					}
					cr, cg, cb, ca := src.At(px, py).RGBA()
					r, g, bl, a, n = r+cr, g+cg, bl+cb, a+ca, n+1
				}
			}
			if n == 0 {
				continue
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), uint8(a / n >> 8)})
		}
	}
	return out
}
