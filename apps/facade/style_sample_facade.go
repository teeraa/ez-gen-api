package facade

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // decode PNG outputs and uploads
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/google/uuid"
)

// StyleSampleScene is drawn in every style (same as cmd/generate-style-samples), so the swatches
// compare like for like. Admins may replace it per generation.
const StyleSampleScene = "A young woman with a red scarf and a canvas backpack stands on a stone path in a misty mountain valley at golden hour, three-quarter view, looking toward a small wooden temple on the hillside. Pine trees in the foreground, soft mist between the ridges, warm low sunlight from the left. Wide 16:9 composition with clear depth. No text, letters, logos or watermarks."

const (
	styleSampleSceneMax = 1500
	// StyleSampleUploadMaxBytes bounds an uploaded picture before it is scaled down.
	StyleSampleUploadMaxBytes = 15 << 20
	// Signed URLs live an hour; the cached list is rebuilt well inside that.
	styleSampleCacheTTL = 5 * time.Minute
	styleSampleW        = 960
	styleSampleH        = 540
)

var styleSampleLabels = map[string]string{"cinematic": "ซีเนมาติก", "anime": "อนิเมะ", "3d": "3D การ์ตูน", "watercolor": "สีน้ำ", "clay": "ดินปั้น", "realistic": "สมจริง"}

type styleSampleStorage interface {
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
	Upload(ctx context.Context, key string, data []byte, kind string) error
}

// StyleSampleFacade keeps the picture of each art style in the film/director series picker.
type StyleSampleFacade struct {
	repo    repo.StyleSampleRepository
	storage styleSampleStorage
	images  modelark.ImageGenerator // nil when no image model is configured

	mu       sync.Mutex
	urls     map[string]string
	cachedAt time.Time
}

func NewStyleSampleFacade(r repo.StyleSampleRepository, storage styleSampleStorage, images modelark.ImageGenerator) *StyleSampleFacade {
	return &StyleSampleFacade{repo: r, storage: storage, images: images}
}

func (f *StyleSampleFacade) invalidate() {
	f.mu.Lock()
	f.urls = nil
	f.mu.Unlock()
}

// URLs returns a signed picture URL for each style an admin has set. Errors leave the styles on
// their defaults rather than failing the caller.
func (f *StyleSampleFacade) URLs(ctx context.Context) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.urls != nil && time.Since(f.cachedAt) < styleSampleCacheTTL {
		return f.urls
	}
	rows, err := f.repo.List(ctx)
	if err != nil {
		log.Printf("[style-samples] list: %v", err)
		return map[string]string{}
	}
	urls := make(map[string]string, len(rows))
	for _, row := range rows {
		if u, _, err := f.storage.SignedURL(ctx, row.ImageKey, signedURLTTL); err == nil {
			urls[row.Style] = u
		} else {
			log.Printf("[style-samples] sign %s: %v", row.Style, err)
		}
	}
	f.urls, f.cachedAt = urls, time.Now()
	return urls
}

func (f *StyleSampleFacade) List(ctx context.Context) (dto.StyleSampleListDTO, error) {
	rows, err := f.repo.List(ctx)
	if err != nil {
		return dto.StyleSampleListDTO{}, err
	}
	byStyle := make(map[string]models.StyleSample, len(rows))
	for _, row := range rows {
		byStyle[row.Style] = row
	}
	out := dto.StyleSampleListDTO{Items: []dto.StyleSampleDTO{}, DefaultScene: StyleSampleScene, CanGenerate: f.images != nil}
	for _, style := range DirectorStyles {
		item := dto.StyleSampleDTO{Style: style, Label: styleSampleLabels[style]}
		if row, ok := byStyle[style]; ok {
			item.Custom, item.Prompt = true, row.Prompt
			updated := row.UpdatedAt.UTC().Format(time.RFC3339)
			item.UpdatedAt = &updated
			if u, _, err := f.storage.SignedURL(ctx, row.ImageKey, signedURLTTL); err == nil {
				item.ImageURL = &u
			}
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func styleSampleKnown(style string) error {
	if DirectorStyleTerm(style) == "" {
		return showcaseInvalid("ไม่รู้จักสไตล์นี้")
	}
	return nil
}

// Generate draws the scene in the style with the image model and makes it the style's picture.
func (f *StyleSampleFacade) Generate(ctx context.Context, user, style, scene string) (dto.StyleSampleDTO, error) {
	if err := styleSampleKnown(style); err != nil {
		return dto.StyleSampleDTO{}, err
	}
	if f.images == nil {
		return dto.StyleSampleDTO{}, &ShowcaseAdminError{Status: 503, Code: "IMAGE_UNAVAILABLE", Message: "ยังไม่ได้ตั้งค่าโมเดลสร้างภาพ"}
	}
	scene = strings.TrimSpace(scene)
	if scene == "" {
		scene = StyleSampleScene
	}
	if utf8.RuneCountInString(scene) > styleSampleSceneMax {
		return dto.StyleSampleDTO{}, showcaseInvalid(fmt.Sprintf("คำบรรยายภาพยาวได้ไม่เกิน %d ตัวอักษร", styleSampleSceneMax))
	}
	genCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	raw, err := f.images.GenerateImage(genCtx, modelark.ImageRequest{Prompt: "Art style: " + DirectorStyleTerm(style) + ".\n" + scene, Size: "2560x1440"})
	if err != nil {
		log.Printf("[style-samples] generate %s: %v", style, err)
		return dto.StyleSampleDTO{}, &ShowcaseAdminError{Status: 502, Code: "PROVIDER_ERROR", Message: "สร้างภาพไม่สำเร็จ กรุณาลองใหม่หรือปรับคำบรรยาย"}
	}
	prompt := scene
	if scene == StyleSampleScene {
		prompt = ""
	}
	return f.save(ctx, user, style, prompt, raw)
}

// Upload makes an admin's own picture the style's picture.
func (f *StyleSampleFacade) Upload(ctx context.Context, user, style string, data []byte) (dto.StyleSampleDTO, error) {
	if err := styleSampleKnown(style); err != nil {
		return dto.StyleSampleDTO{}, err
	}
	if len(data) == 0 || len(data) > StyleSampleUploadMaxBytes {
		return dto.StyleSampleDTO{}, showcaseInvalid("ไฟล์ต้องไม่ว่างและไม่เกิน 15 MB")
	}
	return f.save(ctx, user, style, "", data)
}

func (f *StyleSampleFacade) save(ctx context.Context, user, style, prompt string, raw []byte) (dto.StyleSampleDTO, error) {
	jpg, err := styleSampleJPEG(raw, styleSampleW, styleSampleH)
	if err != nil {
		return dto.StyleSampleDTO{}, showcaseInvalid("อ่านภาพไม่ได้ รองรับ PNG หรือ JPEG")
	}
	key := fmt.Sprintf("style-samples/%s/%s.jpg", style, uuid.NewString())
	if err := f.storage.Upload(ctx, key, jpg, "image/jpeg"); err != nil {
		return dto.StyleSampleDTO{}, fmt.Errorf("upload style sample: %w", err)
	}
	row := &models.StyleSample{Style: style, ImageKey: key, Prompt: prompt, UpdatedAt: time.Now()}
	if uid, err := uuid.Parse(user); err == nil {
		row.UpdatedBy = &uid
	}
	if err := f.repo.Save(ctx, row); err != nil {
		return dto.StyleSampleDTO{}, err
	}
	f.invalidate()
	updated := row.UpdatedAt.UTC().Format(time.RFC3339)
	item := dto.StyleSampleDTO{Style: style, Label: styleSampleLabels[style], Custom: true, Prompt: prompt, UpdatedAt: &updated}
	if u, _, err := f.storage.SignedURL(ctx, key, signedURLTTL); err == nil {
		item.ImageURL = &u
	}
	return item, nil
}

// Reset goes back to the default picture of the style.
func (f *StyleSampleFacade) Reset(ctx context.Context, style string) error {
	if err := styleSampleKnown(style); err != nil {
		return err
	}
	if err := f.repo.Delete(ctx, style); err != nil {
		return err
	}
	f.invalidate()
	return nil
}

// styleSampleJPEG scales a picture to cover w×h (centre crop, box filter) as a JPEG.
func styleSampleJPEG(raw []byte, w, h int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	b := src.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil, fmt.Errorf("empty image")
	}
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
		return nil, err
	}
	return buf.Bytes(), nil
}
