package facade

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/google/uuid"
)

// seeingAnalyzer is the text model that can also read pictures.
type seeingAnalyzer struct {
	*fakeMarketplaceAnalyzer
	calls, images int
	layout        string
	err           error
}

func (a *seeingAnalyzer) DescribeImages(_ context.Context, _, _ string, images [][]byte, mimes []string) (string, error) {
	a.calls++
	a.images = len(images)
	for _, m := range mimes {
		if m != "image/png" {
			return "", errors.New("unexpected type " + m)
		}
	}
	return a.layout, a.err
}

type urlStorage struct{ url string }

func (s urlStorage) SignedURL(context.Context, string, time.Duration) (string, time.Time, error) {
	return s.url, time.Now().Add(time.Hour), nil
}

func TestMarketplacePromoLayoutReachesScriptAndClip(t *testing.T) {
	fx, jobs, p := newPromoFixture(t)
	ctx := context.Background()
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 400)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(buf.Bytes()) }))
	defer srv.Close()
	fx.facade.storage = urlStorage{srv.URL}
	const layout = "PARTS: small LCD on the keyboard deck, top right corner above the last key; not visible from the back."
	ai := &seeingAnalyzer{fakeMarketplaceAnalyzer: fx.ai, layout: layout}
	fx.facade.options.Analyzer = ai
	fx.ai.reply = `{"actor":"human","speaker":"actor","scene":"ช็อต 1: ถือสินค้า","voiceover":"คือตัวนี้มีจอเล็กด้วยนะ"}`

	if _, err := fx.facade.PromoScript(ctx, p.ID, fx.user, MarketplacePromoScriptInput{Style: "ugc_review", DurationSeconds: 15}); err != nil {
		t.Fatalf("script: %v", err)
	}
	if !strings.Contains(fx.ai.prompt, layout) || !strings.Contains(fx.ai.prompt, "ภาษาพูดจริง") {
		t.Fatalf("script prompt misses the layout or the spoken style: %s", fx.ai.prompt)
	}
	in := MarketplacePromoClipInput{Style: "ugc_review", Scene: "ช็อต 1: ถือสินค้า", ImageIDs: []string{p.Images[1].ID}, IdempotencyKey: uuid.NewString()}
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in); err != nil {
		t.Fatalf("clip: %v", err)
	}
	if got := jobs.inputs[0].Prompt; !strings.Contains(got, layout) || !strings.Contains(got, "Part placement:") {
		t.Fatalf("clip prompt misses the layout: %s", got)
	}
	// The clip uses one photo, but the layout is read from all of them, once.
	if ai.calls != 1 || ai.images != 2 {
		t.Fatalf("want one reading of both photos, got %d calls, %d photos", ai.calls, ai.images)
	}

	// A failed reading never stops a clip.
	ai.err, fx.facade.layouts = errors.New("down"), nil
	in.IdempotencyKey = uuid.NewString()
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in); err != nil {
		t.Fatalf("clip without a layout: %v", err)
	}
	if got := jobs.inputs[1].Prompt; strings.Contains(got, "Real layout") || !strings.Contains(got, "Part placement:") {
		t.Fatalf("want only the general placement rules: %s", got)
	}
}

func TestMarketplacePromoActorLipSyncsToTheTake(t *testing.T) {
	fx, jobs, p := newPromoFixture(t)
	old := promoTreatVoice
	promoTreatVoice = func(_ context.Context, raw []byte, _ float64) promoVoiceTake {
		return promoVoiceTake{Audio: raw, Seconds: 7.2}
	}
	t.Cleanup(func() { promoTreatVoice = old })
	in := MarketplacePromoClipInput{Style: "ugc_review", Scene: "ช็อต 1: พูดกับกล้อง", Voiceover: "ขวดนี้เก็บเย็นดีเลยนะ ลองกดตะกร้าดูได้", Voice: &req.CharacterVoiceRequest{VoiceID: "nara"},
		Actor: "human", Speaker: "actor", ImageIDs: []string{p.Images[0].ID}, DurationSeconds: 15, IdempotencyKey: uuid.NewString()}
	if _, err := fx.facade.CreatePromoClip(context.Background(), p.ID, fx.user, in); err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, want := range []string{"lip-syncs to it exactly", "carries on over the picture", "from 0.5 s to 7.7 s"} {
		if !strings.Contains(jobs.inputs[0].Prompt, want) {
			t.Fatalf("prompt misses %q: %s", want, jobs.inputs[0].Prompt)
		}
	}
	// The person acts to the placed track, and the exact take replaces the model's own speech.
	job, v := jobs.inputs[0], fx.facade.options.Voice.Voices.(*fakePromoVoices)
	if string(v.uploads[job.dialogueAudioKey]) != "track-mp3" || string(v.uploads[job.voiceOverlayKey]) != "mp3" || !job.voiceOverlayReplace || job.voiceOverlayAt != promoVoiceOverlayAt || job.voiceSampleKey != "" {
		t.Fatalf("actor voice not wired: %+v", job)
	}
	for _, note := range []string{marketplacePromoVoiceNote, marketplacePromoActorVoiceNote} {
		if utf8.RuneCountInString(note) > filmVoiceNoteMax {
			t.Fatalf("voice note is cut at %d: %d", filmVoiceNoteMax, utf8.RuneCountInString(note))
		}
	}
}
