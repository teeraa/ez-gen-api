package facade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/services/storage"
)

// showcasePosters makes cover pictures for showcase clips stored without one (film shots and
// uploads), so the landing page shows a picture while a clip loads instead of a black box. A cover is
// made once in the background and stored under a name derived from its clip, so a re-made clip gets a
// new one.
type showcasePosters struct {
	storage showcasePosterStorage
	fetch   func(ctx context.Context, url string) ([]byte, string, error)
	extract func(ctx context.Context, video []byte) ([]byte, error)
	done    func()

	mu    sync.Mutex
	tried map[string]time.Time
	busy  sync.Mutex // one clip at a time: a clip is held in memory while its frame is read
}

type showcasePosterStorage interface {
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
	Upload(ctx context.Context, key string, data []byte, kind string) error
}

// showcasePosterRetry is how long a clip whose cover failed is left alone.
const showcasePosterRetry = time.Hour

// WithShowcasePosters turns on covers for clips that have none.
func WithShowcasePosters(f ShowcaseFacade, s showcasePosterStorage, fetch func(context.Context, string) ([]byte, string, error), extract func(context.Context, []byte) ([]byte, error)) {
	if x, ok := f.(*showcaseFacade); ok {
		x.posters = &showcasePosters{storage: s, fetch: fetch, extract: extract, done: x.Invalidate, tried: map[string]time.Time{}}
	}
}

func showcasePosterKey(mediaKey string) string {
	sum := sha256.Sum256([]byte(mediaKey))
	return "showcase/posters/" + hex.EncodeToString(sum[:16]) + ".jpg"
}

// url signs the clip's cover; nil while there is none, and then making it starts.
func (p *showcasePosters) url(ctx context.Context, mediaKey string) *string {
	u, _, err := p.storage.SignedURL(ctx, showcasePosterKey(mediaKey), signedURLTTL)
	if err == nil {
		return &u
	}
	if !storage.IsObjectNotFound(err) {
		log.Printf("[showcase] sign poster: %v", err)
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if at, ok := p.tried[mediaKey]; ok && time.Since(at) < showcasePosterRetry {
		return nil
	}
	p.tried[mediaKey] = time.Now()
	go func() {
		p.busy.Lock()
		defer p.busy.Unlock()
		if err := p.make(mediaKey); err != nil {
			log.Printf("[showcase] poster for %s: %v", mediaKey, err)
			return
		}
		p.done()
	}()
	return nil
}

func (p *showcasePosters) make(mediaKey string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	src, _, err := p.storage.SignedURL(ctx, mediaKey, signedURLTTL)
	if err != nil {
		return fmt.Errorf("sign clip: %w", err)
	}
	video, _, err := p.fetch(ctx, src)
	if err != nil {
		return fmt.Errorf("fetch clip: %w", err)
	}
	picture, err := p.extract(ctx, video)
	if err != nil {
		return err
	}
	return p.storage.Upload(ctx, showcasePosterKey(mediaKey), picture, "image/jpeg")
}
