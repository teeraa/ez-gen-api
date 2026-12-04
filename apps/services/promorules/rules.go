// Package promorules checks the Thai voice-over and shot list of a Marketplace promo clip for
// risky ad claims (สคบ./อย./TikTok TH/Shopee): absolute and superlative claims, health and beauty
// claims, before/after, false urgency, unproven numbers, and fake first-person reviews spoken in a
// voice that is not the seller's own. Must-level hits block the clip; warn-level hits are shown.
// The rules are adapted from the AI clip handoff's rules-th.json (2026-11-13).
package promorules

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/dlclark/regexp2"
)

//go:embed rules-th.json
var rulesJSON []byte

const (
	LevelMust = "must"
	LevelWarn = "warn"
	// Where a hit was found.
	WhereVoiceover = "voiceover"
	WhereScene     = "scene"
)

type rule struct {
	ID            string   `json:"id"`
	Level         string   `json:"level"`
	Patterns      []string `json:"patterns"`
	Message       string   `json:"message"`
	Suggestion    string   `json:"suggestion"`
	SkipIfInFacts bool     `json:"skipIfInFacts"`
	OwnVoiceOK    bool     `json:"ownVoiceOk"`
	VoiceOnly     bool     `json:"voiceOnly"`
	compiled      []*regexp2.Regexp
}

// Hit is one risky phrase.
type Hit struct {
	RuleID     string `json:"ruleId"`
	Level      string `json:"level"`
	Where      string `json:"where"`
	Match      string `json:"match"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
}

// Input is what one check looks at.
type Input struct {
	Voiceover string
	Scene     string
	// Facts are the product fields the seller typed; a matching number or claim there is not risky.
	Facts string
	// OwnVoice: the voice-over is spoken in the seller's own recorded voice, so first-person use is
	// their real statement, not a fake review.
	OwnVoice bool
}

var rules = mustLoad()

func mustLoad() []rule {
	var doc struct {
		Rules []rule `json:"rules"`
	}
	if err := json.Unmarshal(rulesJSON, &doc); err != nil {
		panic(fmt.Sprintf("promorules: bad rules-th.json: %v", err))
	}
	for i := range doc.Rules {
		r := &doc.Rules[i]
		for _, p := range r.Patterns {
			re, err := regexp2.Compile(p, regexp2.IgnoreCase)
			if err != nil {
				panic(fmt.Sprintf("promorules: rule %s pattern %q: %v", r.ID, p, err))
			}
			re.MatchTimeout = 200 * time.Millisecond
			r.compiled = append(r.compiled, re)
		}
	}
	return doc.Rules
}

// Normalize removes whitespace and zero-width characters, lower-cases, and turns Thai digits and
// full-width percent signs into ASCII, which is what the patterns are written against.
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r), r == 0x200b, r == 0x200c, r == 0x200d, r == 0xfeff:
			continue
		case r >= 0x0e50 && r <= 0x0e59: // Thai digits
			b.WriteRune('0' + (r - 0x0e50))
		case r == 0xff05: // full-width percent sign
			b.WriteRune('%')
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// Check returns every distinct hit, must-level first.
func Check(in Input) []Hit {
	facts := Normalize(in.Facts)
	var must, warn []Hit
	seen := map[string]bool{}
	for _, part := range []struct{ where, text string }{{WhereVoiceover, in.Voiceover}, {WhereScene, in.Scene}} {
		text := Normalize(part.text)
		if text == "" {
			continue
		}
		for _, r := range rules {
			if (r.OwnVoiceOK && in.OwnVoice) || (r.VoiceOnly && part.where != WhereVoiceover) {
				continue
			}
			for _, re := range r.compiled {
				m, err := re.FindStringMatch(text)
				for err == nil && m != nil {
					match := m.String()
					key := r.ID + "|" + part.where + "|" + match
					if match != "" && !seen[key] && !(r.SkipIfInFacts && facts != "" && strings.Contains(facts, match)) {
						seen[key] = true
						h := Hit{RuleID: r.ID, Level: r.Level, Where: part.where, Match: match, Message: r.Message, Suggestion: r.Suggestion}
						if r.Level == LevelMust {
							must = append(must, h)
						} else {
							warn = append(warn, h)
						}
					}
					m, err = re.FindNextMatch(m)
				}
			}
		}
	}
	return append(must, warn...)
}

// Blocked reports whether any hit is must-level.
func Blocked(hits []Hit) bool {
	for _, h := range hits {
		if h.Level == LevelMust {
			return true
		}
	}
	return false
}
