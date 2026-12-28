package facade

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"time"
)

// Seedance refuses reference images outside these bounds with a bare 400 InvalidParameter (no field
// named), so promo photos are brought inside them before submission: a small shop photo (a 222 px
// thumbnail, say) is enlarged and a very wide or tall one is padded. The original stays untouched.
const (
	promoImageMinSide    = 300
	promoImageTargetSide = 720
	promoImageMaxSide    = 6000
	promoImageMinRatio   = 0.4
	promoImageMaxRatio   = 2.5
	promoImageMaxBytes   = 30 << 20
)

// MarketplaceMedia stores derived promo files (fitted reference photos).
type MarketplaceMedia interface {
	Upload(ctx context.Context, key string, data []byte, contentType string) error
}

var promoImageHTTP = &http.Client{Timeout: 30 * time.Second}

// fitPromoImages returns the keys to send: each photo that breaks the provider's limits is replaced
// by a fitted JPEG copy. A photo that cannot be read (e.g. WebP) is sent as it is.
func (f *MarketplaceFacade) fitPromoImages(ctx context.Context, userID, requestKey string, keys []string) []string {
	if f.options.Media == nil {
		return keys
	}
	out := make([]string, len(keys))
	for i, key := range keys {
		out[i] = key
		fitted, ok, err := f.fitPromoImage(ctx, key)
		if err != nil {
			log.Printf("[marketplace] promo image %d kept as is: %v", i+1, err)
			continue
		}
		if !ok {
			continue
		}
		next := fmt.Sprintf("marketplace-promos/%s/%s/ref-%d.jpg", userID, requestKey, i+1)
		if err := f.options.Media.Upload(ctx, next, fitted, "image/jpeg"); err != nil {
			log.Printf("[marketplace] promo image %d upload failed, kept as is: %v", i+1, err)
			continue
		}
		out[i] = next
	}
	return out
}

func (f *MarketplaceFacade) fitPromoImage(ctx context.Context, key string) ([]byte, bool, error) {
	data, _, err := f.fetchPromoImage(ctx, key)
	if err != nil {
		return nil, false, err
	}
	return fitPromoImageBytes(data)
}

// fetchPromoImage reads a stored photo and its type, told from the bytes themselves.
func (f *MarketplaceFacade) fetchPromoImage(ctx context.Context, key string) ([]byte, string, error) {
	url, _, err := f.storage.SignedURL(ctx, key, 10*time.Minute)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	res, err := promoImageHTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("fetch status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, promoImageMaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	return data, http.DetectContentType(data), nil
}

// fitPromoImageBytes reports ok=false when the photo is already within limits.
func fitPromoImageBytes(data []byte) ([]byte, bool, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, false, err
	}
	if promoImageFits(cfg.Width, cfg.Height) && len(data) <= promoImageMaxBytes {
		return nil, false, nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false, err
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return nil, false, fmt.Errorf("empty image")
	}
	// Pad to an accepted shape on white (product photos are mostly on light backgrounds).
	cw, ch := w, h
	if r := float64(w) / float64(h); r > promoImageMaxRatio {
		ch = int(float64(w)/promoImageMaxRatio + 0.5)
	} else if r < promoImageMinRatio {
		cw = int(float64(h)*promoImageMinRatio + 0.5)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect((cw-w)/2, (ch-h)/2, (cw-w)/2+w, (ch-h)/2+h), src, src.Bounds().Min, draw.Over)
	// Scale so the short side is comfortable and the long side within the maximum.
	scale := 1.0
	if short := min(cw, ch); short < promoImageMinSide {
		scale = float64(promoImageTargetSide) / float64(short)
	}
	if long := float64(max(cw, ch)) * scale; long > promoImageMaxSide {
		scale *= promoImageMaxSide / long
	}
	img := image.Image(canvas)
	if scale != 1 {
		img = scaleBilinear(canvas, max(1, int(float64(cw)*scale+0.5)), max(1, int(float64(ch)*scale+0.5)))
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		return nil, false, err
	}
	return buf.Bytes(), true, nil
}

func promoImageFits(w, h int) bool {
	if w < promoImageMinSide || h < promoImageMinSide || w > promoImageMaxSide || h > promoImageMaxSide {
		return false
	}
	r := float64(w) / float64(h)
	return r >= promoImageMinRatio && r <= promoImageMaxRatio
}

// scaleBilinear resizes an RGBA image with bilinear filtering (enough for enlarging small photos).
func scaleBilinear(src *image.RGBA, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for y := 0; y < h; y++ {
		fy := (float64(y)+0.5)*float64(sh)/float64(h) - 0.5
		y0 := int(fy)
		if fy < 0 {
			fy, y0 = 0, 0
		}
		y1 := min(y0+1, sh-1)
		ty := fy - float64(y0)
		for x := 0; x < w; x++ {
			fx := (float64(x)+0.5)*float64(sw)/float64(w) - 0.5
			x0 := int(fx)
			if fx < 0 {
				fx, x0 = 0, 0
			}
			x1 := min(x0+1, sw-1)
			tx := fx - float64(x0)
			o := dst.PixOffset(x, y)
			for c := 0; c < 4; c++ {
				p00 := float64(src.Pix[src.PixOffset(x0, y0)+c])
				p10 := float64(src.Pix[src.PixOffset(x1, y0)+c])
				p01 := float64(src.Pix[src.PixOffset(x0, y1)+c])
				p11 := float64(src.Pix[src.PixOffset(x1, y1)+c])
				v := (p00*(1-tx)+p10*tx)*(1-ty) + (p01*(1-tx)+p11*tx)*ty
				dst.Pix[o+c] = uint8(v + 0.5)
			}
		}
	}
	return dst
}
