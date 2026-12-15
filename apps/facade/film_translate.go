package facade

// Thai view of the film's English directions. The planner writes shot directions (action, camera,
// blocking, audio, cuts, delivery) in English because they go straight into the video prompt, where
// English keeps camera terms exact, saves prompt budget and keeps them apart from the Thai lines the
// model must speak. Users read and edit them in Thai: the studio asks for a Thai rendering to show,
// and Thai the user types is translated back to English before the shot is saved. Only the display
// is Thai; the video model always receives English.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"unicode/utf8"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
)

const (
	filmTranslateMaxTexts = 400
	filmTranslateMaxChars = 2000
	filmTranslateMaxTotal = 80000
	// filmTranslateChunk texts go in one model call; chunks run in parallel.
	filmTranslateChunk    = 24
	filmTranslateParallel = 6
	filmTranslateCacheMax = 20000
)

// filmTranslations caches translations by direction and source text, process-wide: a studio that
// reloads the same episode does not pay for the same translation again.
type filmTranslations struct {
	mu sync.Mutex
	m  map[string]string
}

func filmTranslateKey(to, text string) string {
	h := sha256.Sum256([]byte(to + "\x00" + text))
	return hex.EncodeToString(h[:16])
}

func (t *filmTranslations) get(to, text string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.m[filmTranslateKey(to, text)]
	return v, ok
}

func (t *filmTranslations) put(to, text, out string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil || len(t.m) >= filmTranslateCacheMax {
		t.m = map[string]string{}
	}
	t.m[filmTranslateKey(to, text)] = out
}

var filmTranslateCache = &filmTranslations{}

// filmTranslatePrompt asks for a same-length JSON list of translations.
func filmTranslatePrompt(to string, texts []string) string {
	src, _ := json.Marshal(texts)
	var b strings.Builder
	if to == "th" {
		b.WriteString("You translate English directions of a film's shots (what happens, camera, character positions, sound, the way a line is said) into natural Thai for Thai filmmakers to read and edit.\n")
		b.WriteString("Rules: keep the exact meaning and every detail; do not add, drop or explain anything. Keep film terms a Thai crew uses as they are commonly said (close-up, over-the-shoulder, tracking, dolly, pan, tilt, screen-left/screen-right may stay in English inside the Thai sentence) and keep lens sizes, numbers and seconds as written.\n")
	} else {
		b.WriteString("You translate Thai directions of a film's shots (what happens, camera, character positions, sound, the way a line is said) into precise English for a text-to-video model.\n")
		b.WriteString("Rules: keep the exact meaning and every detail; do not add, drop or embellish anything. Use standard English film terms (shot size, lens, angle, movement, screen-left/screen-right, foreground/background). Any part already in English stays as it is.\n")
	}
	b.WriteString("Words that start with @ or # are names of characters and places: copy them exactly, character for character, never translated or transliterated. Text inside quotation marks is spoken dialogue: copy it unchanged.\n")
	b.WriteString(`Return exactly JSON: {"texts":["..."]} with one translation per input, in the same order and the same count.` + "\n")
	fmt.Fprintf(&b, "Input: %s\n", src)
	return b.String()
}

// Translate renders shot directions in Thai (to "th") for display, or the user's Thai edits in
// English (to "en") before a save. Free: it never charges points.
func (f *FilmFacade) Translate(c context.Context, projectID, user string, in req.FilmTranslateRequest) (dto.FilmTranslation, error) {
	if !filmUUID(projectID) {
		return dto.FilmTranslation{}, ErrFilmNotFound
	}
	if in.To != "th" && in.To != "en" {
		return dto.FilmTranslation{}, directorInvalid("to")
	}
	if len(in.Texts) > filmTranslateMaxTexts {
		return dto.FilmTranslation{}, &StoryFlowValidationError{Field: "texts", Message: fmt.Sprintf("แปลได้ครั้งละไม่เกิน %d ข้อความ", filmTranslateMaxTexts)}
	}
	total := 0
	for _, t := range in.Texts {
		n := utf8.RuneCountInString(t)
		if n > filmTranslateMaxChars {
			return dto.FilmTranslation{}, &StoryFlowValidationError{Field: "texts", Message: fmt.Sprintf("ข้อความยาวเกิน %d ตัวอักษร", filmTranslateMaxChars)}
		}
		total += n
	}
	if total > filmTranslateMaxTotal {
		return dto.FilmTranslation{}, &StoryFlowValidationError{Field: "texts", Message: "ข้อความรวมยาวเกินไป"}
	}
	if _, _, _, e := f.store.Episode(c, projectID, user); e != nil {
		return dto.FilmTranslation{}, e
	}
	out := make([]string, len(in.Texts))
	var todo []string
	seen := map[string]bool{}
	for i, t := range in.Texts {
		s := strings.TrimSpace(t)
		if s == "" {
			continue
		}
		if v, ok := filmTranslateCache.get(in.To, s); ok {
			out[i] = v
			continue
		}
		if !seen[s] {
			seen[s] = true
			todo = append(todo, s)
		}
	}
	if len(todo) > 0 {
		if f.options.Analyzer == nil || f.translateModel() == "" {
			return dto.FilmTranslation{}, &DirectorError{Status: 503, Code: "TRANSLATE_UNAVAILABLE", Message: "ระบบแปลยังไม่พร้อมใช้งาน"}
		}
		if e := f.translateMissing(c, in.To, todo); e != nil {
			return dto.FilmTranslation{}, e
		}
		for i, t := range in.Texts {
			if out[i] == "" {
				out[i], _ = filmTranslateCache.get(in.To, strings.TrimSpace(t))
			}
		}
	}
	return dto.FilmTranslation{To: in.To, Texts: out}, nil
}

func (f *FilmFacade) translateModel() string {
	if f.options.TranslateModel != "" {
		return f.options.TranslateModel
	}
	return f.options.AnalysisModel
}

// translateMissing translates texts in parallel chunks into the cache. A Thai-to-English
// translation also remembers the user's Thai for the English it produced, so the studio shows the
// Thai exactly as the user wrote it.
func (f *FilmFacade) translateMissing(c context.Context, to string, texts []string) error {
	type chunk struct{ texts []string }
	var chunks []chunk
	for i := 0; i < len(texts); i += filmTranslateChunk {
		chunks = append(chunks, chunk{texts[i:min(i+filmTranslateChunk, len(texts))]})
	}
	errs := make([]error, len(chunks))
	sem := make(chan struct{}, filmTranslateParallel)
	var wg sync.WaitGroup
	for k := range chunks {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			src := chunks[k].texts
			var ans struct {
				Texts []string `json:"texts"`
			}
			prompt := filmTranslatePrompt(to, src)
			var e error
			for try := 0; try < 2; try++ {
				ans.Texts = nil
				var text string
				if text, e = f.options.Analyzer.Analyze(c, f.translateModel(), prompt); e != nil {
					continue
				}
				if e = directorDecodeJSON(text, &ans); e != nil {
					continue
				}
				if len(ans.Texts) != len(src) {
					e = fmt.Errorf("got %d translations for %d texts", len(ans.Texts), len(src))
					continue
				}
				break
			}
			if e != nil {
				errs[k] = e
				return
			}
			for i, s := range src {
				t := strings.TrimSpace(ans.Texts[i])
				if t == "" {
					t = s
				}
				filmTranslateCache.put(to, s, t)
				if to == "en" {
					filmTranslateCache.put("th", t, s)
				}
			}
		}(k)
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			log.Printf("film: translate to=%s failed: %v", to, e)
			return &DirectorError{Status: 502, Code: "TRANSLATE_FAILED", Message: "แปลข้อความไม่สำเร็จ กรุณาลองใหม่"}
		}
	}
	return nil
}
