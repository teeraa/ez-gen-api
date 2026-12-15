package claude

import (
	"bytes"
	"image"
	"image/png"
	"math/rand"
	"testing"
)

func TestFitImageScalesLargePortraits(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2400, 3200))
	r := rand.New(rand.NewSource(1))
	for i := range img.Pix {
		img.Pix[i] = uint8(r.Intn(256))
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out, mime := fitImage(buf.Bytes(), "image/png")
	cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || mime != "image/jpeg" || max(cfg.Width, cfg.Height) > imageMaxSide || len(out) > imageSendMax {
		t.Fatalf("got %s %dx%d %d bytes err=%v", mime, cfg.Width, cfg.Height, len(out), err)
	}
	buf.Reset()
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 400)))
	if o, m := fitImage(buf.Bytes(), "image/png"); m != "image/png" || len(o) != buf.Len() {
		t.Fatal("a small image is sent unchanged")
	}
}
