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
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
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

// filmTranslateItem is one text to translate; Max (to "en" only) is the length the stored English
// field allows, in characters.
type filmTranslateItem struct {
	Text string `json:"text"`
	Max  int    `json:"max,omitempty"`
}

// filmTranslateCacheTo keys the cache by direction and, for English, by the length limit: the same
// Thai fits a shorter field only in a shorter English.
func filmTranslateCacheTo(to string, max int) string {
	if to == "en" && max > 0 {
		return fmt.Sprintf("en/%d", max)
	}
	return to
}

// filmTranslatePrompt asks for a same-length JSON list of translations.
func filmTranslatePrompt(to string, items []filmTranslateItem) string {
	var src []byte
	if to == "en" {
		src, _ = json.Marshal(items)
	} else {
		texts := make([]string, len(items))
		for i, it := range items {
			texts[i] = it.Text
		}
		src, _ = json.Marshal(texts)
	}
	var b strings.Builder
	if to == "th" {
		b.WriteString("You translate English directions of a film's shots (what happens, camera, character positions, sound, the way a line is said) into natural Thai for Thai filmmakers to read and edit.\n")
		b.WriteString("Rules: keep the exact meaning and every detail; do not add, drop or explain anything. Keep film terms a Thai crew uses as they are commonly said (close-up, over-the-shoulder, tracking, dolly, pan, tilt, screen-left/screen-right may stay in English inside the Thai sentence) and keep lens sizes, numbers and seconds as written.\n")
	} else {
		b.WriteString("You translate Thai directions of a film's shots (what happens, camera, character positions, sound, the way a line is said) into precise English for a text-to-video model.\n")
		b.WriteString("Rules: keep the exact meaning and every detail; do not add or embellish anything. Use standard English film terms (shot size, lens, angle, movement, screen-left/screen-right, foreground/background). Any part already in English stays as it is.\n")
		b.WriteString("Each input has \"max\": its translation must be at most that many characters, spaces and punctuation included (English runs longer than Thai). When it would be longer, write it compactly: short clauses, no filler words, concise film terms; keep the concrete details (who, where, what moves, lens, light) and drop only wording.\n")
	}
	b.WriteString("Words that start with @ or # are names of characters and places: copy them exactly, character for character, never translated or transliterated. Text inside quotation marks is spoken dialogue: copy it unchanged.\n")
	b.WriteString(`Return exactly JSON: {"texts":["..."]} with one translation per input, in the same order and the same count.` + "\n")
	fmt.Fprintf(&b, "Input: %s\n", src)
	return b.String()
}

// filmTrimTo cuts an English direction to max characters at the last clause or word boundary.
func filmTrimTo(s string, max int) string {
	r := []rune(s)
	if max <= 0 || len(r) <= max {
		return s
	}
	cut := string(r[:max])
	for _, sep := range []string{". ", "; ", ", ", " "} {
		if i := strings.LastIndex(cut, sep); i > len(cut)/2 {
			return strings.TrimRight(cut[:i], " ,;") + map[bool]string{true: ".", false: ""}[sep == ". "]
		}
	}
	return cut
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
	if len(in.Max) != 0 && len(in.Max) != len(in.Texts) {
		return dto.FilmTranslation{}, directorInvalid("max")
	}
	maxOf := func(i int) int {
		if in.To != "en" || i >= len(in.Max) || in.Max[i] < 0 {
			return 0
		}
		return in.Max[i]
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
	_, series, _, e := f.store.Episode(c, projectID, user)
	if e != nil {
		return dto.FilmTranslation{}, e
	}
	out := make([]string, len(in.Texts))
	var todo []filmTranslateItem
	seen := map[filmTranslateItem]bool{}
	for i, t := range in.Texts {
		it := filmTranslateItem{Text: strings.TrimSpace(t), Max: maxOf(i)}
		if it.Text == "" {
			continue
		}
		if v, ok := filmTranslateCache.get(filmTranslateCacheTo(in.To, it.Max), it.Text); ok {
			out[i] = v
			continue
		}
		if !seen[it] {
			seen[it] = true
			todo = append(todo, it)
		}
	}
	if len(todo) > 0 {
		if f.translator() == nil || f.translateModel() == "" {
			return dto.FilmTranslation{}, &DirectorError{Status: 503, Code: "TRANSLATE_UNAVAILABLE", Message: "ระบบแปลยังไม่พร้อมใช้งาน"}
		}
		if e := f.translateMissing(c, in.To, todo); e != nil {
			return dto.FilmTranslation{}, e
		}
		for i, t := range in.Texts {
			if out[i] == "" {
				out[i], _ = filmTranslateCache.get(filmTranslateCacheTo(in.To, maxOf(i)), strings.TrimSpace(t))
			}
		}
	}
	// The translator sometimes cuts a Thai name short ("@ปั้" for @ปั้น): write names in full.
	if series != nil {
		if elements, e := f.store.Elements(c, series.ID.String(), user); e == nil {
			byID := filmElementMap(elements)
			for i := range out {
				out[i] = filmFixMentions(out[i], byID)
			}
		}
	}
	return dto.FilmTranslation{To: in.To, Texts: out}, nil
}

// translator is the analyzer that translates: its own provider when one is set, else the planner.
func (f *FilmFacade) translator() modelark.StoryFlowAnalyzer {
	if f.options.Translator != nil {
		return f.options.Translator
	}
	return f.options.Analyzer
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
func (f *FilmFacade) translateMissing(c context.Context, to string, texts []filmTranslateItem) error {
	type chunk struct{ texts []filmTranslateItem }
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
			got, e := f.translateAsk(c, filmTranslatePrompt(to, src), len(src))
			if e != nil {
				errs[k] = e
				return
			}
			// English over its field's limit is condensed once more, then cut at a clause boundary.
			var long []filmTranslateItem
			var at []int
			for i, s := range src {
				if got[i] = strings.TrimSpace(got[i]); got[i] == "" {
					got[i] = s.Text
				}
				if s.Max > 0 && utf8.RuneCountInString(got[i]) > s.Max {
					long, at = append(long, filmTranslateItem{Text: got[i], Max: s.Max}), append(at, i)
				}
			}
			if len(long) > 0 {
				if short, e := f.translateAsk(c, filmShortenPrompt(long), len(long)); e == nil {
					for n, i := range at {
						if t := strings.TrimSpace(short[n]); t != "" {
							got[i] = t
						}
					}
				}
				for _, i := range at {
					got[i] = filmTrimTo(got[i], src[i].Max)
				}
			}
			for i, s := range src {
				filmTranslateCache.put(filmTranslateCacheTo(to, s.Max), s.Text, got[i])
				if to == "en" {
					filmTranslateCache.put("th", got[i], s.Text)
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

// translateAsk runs one translation prompt and returns n texts. A bad answer is asked once more;
// when the translator's provider fails (a Gemini 503 at peak demand), the story planner translates
// instead, so a busy provider never blocks the studio or a save.
func (f *FilmFacade) translateAsk(c context.Context, prompt string, n int) ([]string, error) {
	type route struct {
		a     modelark.StoryFlowAnalyzer
		model string
	}
	routes := []route{{f.translator(), f.translateModel()}}
	if f.options.Translator != nil && f.options.Analyzer != nil && f.options.AnalysisModel != "" {
		routes = append(routes, route{f.options.Analyzer, f.options.AnalysisModel})
	}
	var e error
	for i, r := range routes {
		if i > 0 {
			log.Printf("film: translate falls back to model=%s after: %v", r.model, e)
		}
		for try := 0; try < 2; try++ {
			var ans struct {
				Texts []string `json:"texts"`
			}
			var text string
			if text, e = r.a.Analyze(c, r.model, prompt); e != nil {
				break // the provider failed: retrying it here only adds its own retries again
			}
			if e = directorDecodeJSON(text, &ans); e != nil {
				continue
			}
			if len(ans.Texts) != n {
				e = fmt.Errorf("got %d translations for %d texts", len(ans.Texts), n)
				continue
			}
			return ans.Texts, nil
		}
	}
	return nil, e
}

// filmShortenPrompt condenses English directions to their fields' limits.
func filmShortenPrompt(items []filmTranslateItem) string {
	src, _ := json.Marshal(items)
	return "You shorten English directions of a film's shots for a text-to-video model. Rewrite each \"text\" in at most \"max\" characters, spaces and punctuation included: compact clauses, concise film terms, no filler; keep who, where, what moves, lens and light. Words that start with @ or # are names: copy them exactly. Text inside quotation marks is spoken dialogue: copy it unchanged.\n" +
		`Return exactly JSON: {"texts":["..."]} with one result per input, in the same order and the same count.` + "\n" +
		"Input: " + string(src) + "\n"
}
