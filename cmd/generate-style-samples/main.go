// Command generate-style-samples renders the picture shown for each art style when a series is
// created (cinematic, anime, 3d, watercolor, clay, realistic). Every style draws the same scene
// with the exact style wording the film and director prompts use, so the swatches compare like
// for like. It calls the configured image model (ARK_IMAGE_*) once per missing style and writes
// 960x540 JPEGs into the web app's public folder, served at /media/styles/<style>.jpg.
//
//	go run ./cmd/generate-style-samples            # only styles without a picture
//	go run ./cmd/generate-style-samples -force     # redo every style
//	go run ./cmd/generate-style-samples -style anime,clay
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	facade "github.com/ez-gen/ez-gen-api/apps/facades/facade_open_api"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/ez-gen/ez-gen-api/pkgs/configs"
	"github.com/joho/godotenv"
)

// scene is the same for every style; only the art-style line changes.
const scene = "A young woman with a red scarf and a canvas backpack stands on a stone path in a misty mountain valley at golden hour, three-quarter view, looking toward a small wooden temple on the hillside. Pine trees in the foreground, soft mist between the ridges, warm low sunlight from the left. Wide 16:9 composition with clear depth. No text, letters, logos or watermarks."

func main() {
	out := flag.String("out", "../ez-gen-web/public/media/styles", "folder for the JPEGs")
	force := flag.Bool("force", false, "regenerate styles that already have a picture")
	only := flag.String("style", "", "comma-separated style ids (default: all)")
	flag.Parse()
	_ = godotenv.Load(".env")
	cfg := configs.Load()
	if cfg.ArkImageAPIKey == "" {
		fmt.Fprintln(os.Stderr, "ARK_IMAGE_API_KEY / ARK_API_KEY is not set")
		os.Exit(1)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	styles := facade.DirectorStyles
	if *only != "" {
		styles = strings.Split(*only, ",")
	}
	client := modelark.NewImageClient(cfg.ArkImageAPIKey, cfg.ArkImageBaseURL, cfg.ArkImageModel)
	failed := 0
	for _, style := range styles {
		style = strings.TrimSpace(style)
		term := facade.DirectorStyleTerm(style)
		if term == "" {
			fmt.Fprintf(os.Stderr, "%s: unknown style\n", style)
			failed++
			continue
		}
		path := filepath.Join(*out, style+".jpg")
		if _, err := os.Stat(path); err == nil && !*force {
			fmt.Printf("%s: already there, skipped (-force to redo)\n", style)
			continue
		}
		fmt.Printf("%s: generating…\n", style)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		raw, err := client.GenerateImage(ctx, modelark.ImageRequest{Prompt: "Art style: " + term + ".\n" + scene, Size: "2560x1440"})
		cancel()
		if err == nil {
			err = writeJPEG(path, raw, 960, 540)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", style, err)
			failed++
			continue
		}
		fmt.Printf("%s: saved %s\n", style, path)
	}
	if failed > 0 {
		os.Exit(1)
	}
}

// writeJPEG scales the picture to cover w×h (centre crop, box filter) and saves it as a JPEG.
func writeJPEG(path string, raw []byte, w, h int) error {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	b := src.Bounds()
	scale := max(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	cw, ch := float64(w)/scale, float64(h)/scale
	x0, y0 := float64(b.Min.X)+(float64(b.Dx())-cw)/2, float64(b.Min.Y)+(float64(b.Dy())-ch)/2
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy0, sy1 := int(y0+float64(y)/scale), int(y0+float64(y+1)/scale)
		for x := 0; x < w; x++ {
			sx0, sx1 := int(x0+float64(x)/scale), int(x0+float64(x+1)/scale)
			var r, g, bl, n uint64
			for sy := sy0; sy < max(sy1, sy0+1); sy++ {
				for sx := sx0; sx < max(sx1, sx0+1); sx++ {
					cr, cg, cb, _ := src.At(sx, sy).RGBA()
					r, g, bl, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), n+1
				}
			}
			dst.Set(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 84}); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
