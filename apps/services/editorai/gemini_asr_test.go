package editorai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

func TestNormalizeGeminiTranscript(t *testing.T) {
	t.Parallel()
	clip := Audio{AssetID: "a1", Duration: 5}

	// No speech collapses to the empty shape even if the model sends stray text/segments.
	empty := normalizeGeminiTranscript(clip, "th", false, "junk", []models.EditorAISpeech{{Start: 0, End: 1}})
	if empty.HasSpeech || empty.Text != "" || len(empty.Segments) != 0 || empty.AssetID != "a1" {
		t.Fatalf("no-speech not collapsed: %+v", empty)
	}

	// Overshooting timestamps are clamped into the clip and its segment.
	got := normalizeGeminiTranscript(clip, strings.Repeat("x", 40), true, "hello", []models.EditorAISpeech{
		{Start: -1, End: 9, Text: "hello", Words: []models.EditorAIWord{{Start: -2, End: 99, Text: "hello"}}},
	})
	if len(got.Language) != 32 {
		t.Fatalf("language not bounded: %d", len(got.Language))
	}
	seg := got.Segments[0]
	if seg.Start != 0 || seg.End != 5 {
		t.Fatalf("segment not clamped: %+v", seg)
	}
	if w := seg.Words[0]; w.Start != 0 || w.End != 5 {
		t.Fatalf("word not clamped to segment: %+v", w)
	}
}

func TestGeminiASRTranscribe(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	dir := t.TempDir()
	wav := filepath.Join(dir, "clip.wav")
	// 0.5 s of silence is enough to exercise transcode → inline → parse.
	if exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-t", "0.5", "-c:a", "pcm_s16le", "-y", wav).Run() != nil {
		t.Skip("ffmpeg cannot synthesize fixture audio")
	}

	var sawAudio, sawKey bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawKey = r.Header.Get("x-goog-api-key") == "private-test-key" && !strings.Contains(r.URL.String(), "private-test-key")
		var body struct {
			Contents []struct {
				Parts []struct {
					Inline *struct {
						MIME string `json:"mimeType"`
						Data string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"contents"`
		}
		if json.NewDecoder(r.Body).Decode(&body) == nil {
			for _, c := range body.Contents {
				for _, p := range c.Parts {
					if p.Inline != nil && p.Inline.MIME == "audio/flac" && p.Inline.Data != "" {
						sawAudio = true
					}
				}
			}
		}
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"{\"language\":\"th\",\"hasSpeech\":true,\"text\":\"สวัสดี\",\"segments\":[{\"start\":0,\"end\":0.4,\"text\":\"สวัสดี\",\"words\":[{\"start\":0,\"end\":0.4,\"text\":\"สวัสดี\"}]}]}"}]}}]}`))
	}))
	defer server.Close()

	a := NewGeminiASRWithEndpoint("private-test-key", "gemini-3.5-flash-lite", "test-v1", server.URL, server.Client())
	rows, err := a.Transcribe(context.Background(), []Audio{{AssetID: "a1", Path: wav, Duration: 0.5}})
	if err != nil {
		t.Fatal(err)
	}
	if !sawKey || !sawAudio {
		t.Fatalf("request shape wrong: key=%v audio=%v", sawKey, sawAudio)
	}
	if len(rows) != 1 || rows[0].AssetID != "a1" || !rows[0].HasSpeech || rows[0].Language != "th" || len(rows[0].Segments) != 1 {
		t.Fatalf("transcript mapping wrong: %+v", rows)
	}
	if rows[0].Segments[0].End > 0.5 {
		t.Fatalf("timestamp not clamped to clip: %+v", rows[0].Segments[0])
	}
}

func TestGeminiASRUnavailable(t *testing.T) {
	t.Parallel()
	if (&GeminiASR{}).Available() {
		t.Fatal("empty gemini ASR must be unavailable")
	}
	if _, err := (&GeminiASR{}).Transcribe(context.Background(), []Audio{{AssetID: "a"}}); err != ErrASR {
		t.Fatalf("unavailable must fail closed: %v", err)
	}
	if !strings.Contains(NewGeminiASR("k", "m", "v").Signature(), "gemini-asr:m:v") {
		t.Fatal("signature must namespace model+version")
	}
}
