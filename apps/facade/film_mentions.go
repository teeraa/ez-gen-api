package facade

import (
	"sort"
	"strings"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

// A shot's text names characters as "@name" (the planner and the shot editor both write them),
// but only CharacterIDs decide which reference images go to the video model. A character named
// in the text but missing from the list was drawn from words alone (a stranger or a borrowed
// costume), so every named character is attached to the shot.

// filmShotMentionText is the shot text that can name characters (not the spoken lines).
func filmShotMentionText(sh *filmShot) string {
	parts := []string{sh.Action, sh.Camera, sh.Blocking, sh.Audio}
	for _, c := range sh.Cuts {
		parts = append(parts, c.Camera, c.Action)
	}
	return strings.Join(parts, "\n")
}

// filmMentionedCharacters lists the characters a text names as "@name", in order of first
// mention. At each "@" the longest matching name wins, so "@ต้นข้าว" never also counts as "@ต้น".
func filmMentionedCharacters(text string, elements map[string]*models.FilmElement) []string {
	if !strings.Contains(text, "@") {
		return nil
	}
	chars := make([]*models.FilmElement, 0, len(elements))
	for _, el := range elements {
		if el != nil && el.Kind == "character" && el.Name != "" {
			chars = append(chars, el)
		}
	}
	sort.Slice(chars, func(i, j int) bool {
		if len(chars[i].Name) != len(chars[j].Name) {
			return len(chars[i].Name) > len(chars[j].Name)
		}
		return chars[i].ID.String() < chars[j].ID.String()
	})
	out, seen := []string{}, map[string]bool{}
	for rest := text; ; {
		at := strings.Index(rest, "@")
		if at < 0 {
			break
		}
		rest = rest[at+1:]
		for _, el := range chars {
			if strings.HasPrefix(rest, el.Name) {
				if id := el.ID.String(); !seen[id] {
					seen[id] = true
					out = append(out, id)
				}
				rest = rest[len(el.Name):]
				break
			}
		}
	}
	return out
}

// filmAttachMentioned adds the characters a shot's text names to its CharacterIDs (up to the
// character limit) and returns the ids it added.
func filmAttachMentioned(sh *filmShot, elements map[string]*models.FilmElement) []string {
	have := map[string]bool{}
	for _, id := range sh.CharacterIDs {
		have[id] = true
	}
	added := []string{}
	for _, id := range filmMentionedCharacters(filmShotMentionText(sh), elements) {
		if have[id] || len(sh.CharacterIDs) >= filmMaxCharacters {
			continue
		}
		have[id] = true
		sh.CharacterIDs = append(sh.CharacterIDs, id)
		added = append(added, id)
	}
	return added
}
