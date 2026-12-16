package editorai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

// GeminiASR transcribes with the hosted Gemini audio model instead of a local
// (Whisper/Typhoon) runner. Audio is re-encoded to FLAC so a full source fits in
// one inline request; speech lives only in the request body, never on disk here.
type GeminiASR struct {
	key, model, version, endpoint string
	client                        *http.Client
}

func NewGeminiASR(key, model, version string) *GeminiASR {
	return NewGeminiASRWithEndpoint(key, model, version, "https://generativelanguage.googleapis.com/v1beta", &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }})
}

// The alternate endpoint is dependency injection for an isolated fixture, never a client-supplied URL.
func NewGeminiASRWithEndpoint(key, model, version, endpoint string, client *http.Client) *GeminiASR {
	return &GeminiASR{key: key, model: model, version: version, endpoint: strings.TrimRight(endpoint, "/"), client: client}
}

func (a *GeminiASR) Available() bool {
	return a != nil && a.key != "" && a.model != "" && a.version != "" && a.client != nil
}

// Signature namespaces the ASR cache. It encodes the model, the ops-pinned version
// and the prompt/encoding revision so switching away from a local runner (or bumping
// the prompt) invalidates stored transcripts instead of reusing a different model's.
func (a *GeminiASR) Signature() string {
	return "gemini-asr:" + a.model + ":" + a.version + ":flac16k:words-v1:prompt-v1"
}

// transcodeFLAC re-encodes the already-extracted 16 kHz mono WAV to FLAC (lossless,
// ~2-3x smaller) so long sources stay within the inline-request limit.
func (a *GeminiASR) transcodeFLAC(ctx context.Context, path string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", path, "-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "flac", "-f", "flac", "pipe:1")
	configureProcess(cmd)
	out := &boundedBuffer{limit: 14 << 20} // keep base64 payload under the ~20 MiB inline ceiling
	cmd.Stdout = out
	cmd.Stderr = &boundedBuffer{limit: 8 << 10}
	if cmd.Run() != nil {
		return nil, ErrASR
	}
	if out.Len() == 0 {
		return nil, ErrASR
	}
	return out.Bytes(), nil
}

var geminiASRSchema = json.RawMessage(`{
"type":"object",
"properties":{
"language":{"type":"string"},
"hasSpeech":{"type":"boolean"},
"text":{"type":"string"},
"segments":{"type":"array","items":{"type":"object","properties":{
"start":{"type":"number"},"end":{"type":"number"},"text":{"type":"string"},
"words":{"type":"array","items":{"type":"object","properties":{"start":{"type":"number"},"end":{"type":"number"},"text":{"type":"string"}},"required":["start","end","text"]}}
},"required":["start","end","text"]}}
},
"required":["language","hasSpeech","text","segments"]
}`)

const geminiASRSystem = "You are a speech transcription engine. Transcribe the audio verbatim in the language actually spoken; never translate. Return start/end timestamps in seconds measured from the start of the clip for every segment and every word. Set hasSpeech to false (with empty text and segments) when the clip contains no intelligible speech. Timestamps must be non-negative, ordered, and within the clip duration."

func (a *GeminiASR) transcribeOne(ctx context.Context, clip Audio) (models.EditorAITranscript, error) {
	flac, err := a.transcodeFLAC(ctx, clip.Path)
	if err != nil {
		return models.EditorAITranscript{}, err
	}
	prompt := "Transcribe this clip. Its duration is " + strconv.FormatFloat(clip.Duration, 'f', 3, 64) + " seconds."
	parts := []geminiPart{{Text: prompt}, {Inline: &inlineData{MIME: "audio/flac", Data: base64.StdEncoding.EncodeToString(flac)}}}
	body := struct {
		System     geminiContent   `json:"systemInstruction"`
		Contents   []geminiContent `json:"contents"`
		Generation struct {
			MaxOutputTokens int `json:"maxOutputTokens"`
			ResponseFormat  struct {
				Text struct {
					MIME   string          `json:"mimeType"`
					Schema json.RawMessage `json:"schema"`
				} `json:"text"`
			} `json:"responseFormat"`
		} `json:"generationConfig"`
	}{System: geminiContent{Parts: []geminiPart{{Text: geminiASRSystem}}}, Contents: []geminiContent{{Role: "user", Parts: parts}}}
	body.Generation.MaxOutputTokens = 65536
	body.Generation.ResponseFormat.Text.MIME = "APPLICATION_JSON"
	body.Generation.ResponseFormat.Text.Schema = geminiASRSchema
	raw, err := json.Marshal(body)
	if err != nil {
		return models.EditorAITranscript{}, ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint+"/models/"+url.PathEscape(a.model)+":generateContent", bytes.NewReader(raw))
	if err != nil {
		return models.EditorAITranscript{}, ErrUnavailable
	}
	req.Header.Set("x-goog-api-key", a.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return models.EditorAITranscript{}, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return models.EditorAITranscript{}, &RateError{RetryAt: time.Now().UTC().Add(retryAfter(res.Header.Get("Retry-After")))}
	}
	if res.StatusCode != 200 {
		log.Printf("editorai: gemini asr model=%s http=%d %s", a.model, res.StatusCode, geminiErrorSummary(res.Body))
		return models.EditorAITranscript{}, ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
	if err != nil {
		return models.EditorAITranscript{}, ErrUnavailable
	}
	if len(data) > 4<<20 {
		return models.EditorAITranscript{}, ErrInvalid
	}
	var out geminiResponse
	if json.Unmarshal(data, &out) != nil || len(out.Candidates) != 1 || out.Candidates[0].FinishReason != "STOP" {
		return models.EditorAITranscript{}, ErrInvalid
	}
	text := ""
	for _, part := range out.Candidates[0].Content.Parts {
		text += part.Text
	}
	if text == "" || !json.Valid([]byte(text)) {
		return models.EditorAITranscript{}, ErrInvalid
	}
	var parsed struct {
		Language  string                  `json:"language"`
		HasSpeech bool                    `json:"hasSpeech"`
		Text      string                  `json:"text"`
		Segments  []models.EditorAISpeech `json:"segments"`
	}
	if json.Unmarshal([]byte(text), &parsed) != nil {
		return models.EditorAITranscript{}, ErrInvalid
	}
	return normalizeGeminiTranscript(clip, parsed.Language, parsed.HasSpeech, parsed.Text, parsed.Segments), nil
}

// normalizeGeminiTranscript clamps model timestamps to the clip so small overshoots
// don't fail downstream validation, and forces the no-speech shape to be empty.
func normalizeGeminiTranscript(clip Audio, language string, hasSpeech bool, text string, segments []models.EditorAISpeech) models.EditorAITranscript {
	if len(language) > 32 {
		language = language[:32]
	}
	if !hasSpeech || strings.TrimSpace(text) == "" || len(segments) == 0 {
		return models.EditorAITranscript{AssetID: clip.AssetID, Language: language, Text: "", HasSpeech: false, Segments: []models.EditorAISpeech{}}
	}
	clamp := func(v, lo, hi float64) float64 {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	for i := range segments {
		segments[i].Start = clamp(segments[i].Start, 0, clip.Duration)
		segments[i].End = clamp(segments[i].End, segments[i].Start, clip.Duration)
		for w := range segments[i].Words {
			segments[i].Words[w].Start = clamp(segments[i].Words[w].Start, segments[i].Start, segments[i].End)
			segments[i].Words[w].End = clamp(segments[i].Words[w].End, segments[i].Words[w].Start, segments[i].End)
		}
	}
	return models.EditorAITranscript{AssetID: clip.AssetID, Language: language, Text: text, HasSpeech: true, Segments: segments}
}

func (a *GeminiASR) Transcribe(ctx context.Context, audio []Audio) ([]models.EditorAITranscript, error) {
	if !a.Available() {
		return nil, ErrASR
	}
	if len(audio) == 0 || len(audio) > 8 {
		return nil, ErrTooLarge
	}
	out := make([]models.EditorAITranscript, 0, len(audio))
	for _, clip := range audio {
		t, err := a.transcribeOne(ctx, clip)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}
