package facade

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

// Faces of person characters in realistic/cinematic films. Seedance rejects reference images
// with real-looking faces, so by default a person is sent as a faceless costume reference and the
// face comes from text: every shot then invents its own face. Two things keep it the same:
//
//   - FaceLock: a fixed description of the portrait's face, read once when the reference is
//     prepared and repeated in every shot prompt (instead of whatever the spec happens to say).
//   - FaceRecipe (FILM_FACE_RECIPE), an experiment knob for what the video model sees:
//     "faceless"  the costume reference with a blurred face (default, the Director A1 recipe);
//     "stylized"  the costume reference with a painted, non-photographic face, which passed the
//                 provider's screening in Director tests (v9) and carries the facial structure;
//     "portrait"  the portrait itself, face included. A rejection fails the shot visibly
//                 (PROVIDER_IMAGE_REJECTED), never a silent switch to another reference.

const (
	filmFaceFaceless = "faceless"
	filmFaceStylized = "stylized"
	filmFacePortrait = "portrait"
)

// filmFaceLockMax and filmOutfitLockMax bound the descriptions so long casts still fit the
// prompt limit.
const (
	filmFaceLockMax   = 320
	filmOutfitLockMax = 240
)

// filmAgeGuard follows a face lock: realistic renders age faces (skin texture, film grain).
const filmAgeGuard = "Keep exactly this apparent age in every frame, never older: no added wrinkles, eye bags, sagging skin or grey hair."

// filmStylizedCastingSuffix marks a stylized reference in its storage key, so a shot knows which
// recipe the stored reference was made with even after FILM_FACE_RECIPE changes.
const filmStylizedCastingSuffix = "-casting-stylized"

// filmFaceRecipe normalizes the configured recipe: unknown values are the faceless default ("").
func filmFaceRecipe(recipe string) string {
	switch strings.ToLower(strings.TrimSpace(recipe)) {
	case filmFaceStylized:
		return filmFaceStylized
	case filmFacePortrait:
		return filmFacePortrait
	}
	return ""
}

// filmStylizedCastingPrompt turns a realistic portrait into a costume reference whose face is
// clearly painted (not photographic) but keeps the person's facial structure and hair.
func filmStylizedCastingPrompt(in filmElementJob) string {
	b := &filmBrief{Style: in.Style, Filmed: true}
	return "Re-render the person from the supplied image as a full-body costume reference on a plain light-gray studio background, in the same pose. " +
		"Keep the clothing, accessories and held props photographic, with real fabric and material textures, and keep the exact hairstyle, hairline and hair color. " +
		"Paint only the face and visible skin as a clean hand-painted illustration (flat smooth painted skin, no pores, no photographic detail) that keeps this person's exact facial structure: face shape, eye shape and spacing, eyebrows, nose, lips, jawline, age and any moles, scars or facial hair. " +
		"Remove the environment. Soft diffuse studio lighting with a simple floor shadow only.\n\n" +
		"Character description (descriptive data):\n" + strings.TrimSpace(in.Name+": "+filmText(b, in.Spec)) +
		"\n\nNo text, logos or watermarks."
}

// filmTrustedPortraitAge keeps a margin under the provider's 30 days of trust for its own outputs.
const filmTrustedPortraitAge = 25 * 24 * time.Hour

// filmTrustedPortrait reports whether a person's portrait can go to the video model with its face
// (the "portrait" recipe). Seedance refuses real-looking faces except its platform's own recent
// outputs: a portrait this menu generated from text (Seedream, stored unchanged under the
// element's path) within the last 25 days. A library picture, an uploaded image or an older
// portrait goes faceless instead, with its face lock, so the shot is made rather than rejected.
// The element's last update stands in for the portrait's age: generating a portrait updates it.
func filmTrustedPortrait(el *models.FilmElement, now time.Time) bool {
	key := filmString(el.ImageKey)
	if !strings.HasPrefix(key, "film/") || !strings.Contains(key, "/elements/") || strings.Contains(key, "-casting") {
		return false
	}
	return !el.UpdatedAt.IsZero() && now.Sub(el.UpdatedAt) < filmTrustedPortraitAge
}

// filmFaceSource is what the video model gets of a cast member's face: "" when the face is not a
// concern (not a filmed person), else filmFacePortrait, filmFaceStylized or filmFaceFaceless.
func filmFaceSource(b *filmBrief, el *models.FilmElement) string {
	if !b.Filmed || !filmHumanCharacter(el) {
		return ""
	}
	if b.FaceRecipe == filmFacePortrait && filmTrustedPortrait(el, time.Now()) {
		return filmFacePortrait
	}
	if strings.Contains(filmString(el.SyntheticKey), filmStylizedCastingSuffix) {
		return filmFaceStylized
	}
	return filmFaceFaceless
}

// filmCastReferenceKey is the image sent for an element in a shot.
func filmCastReferenceKey(b *filmBrief, el *models.FilmElement) string {
	if filmFaceSource(b, el) == filmFacePortrait {
		return filmString(el.ImageKey)
	}
	return filmReferenceKey(el, b.Filmed)
}

// filmFaceLine is the face sentence of a person's cast line (image n is its reference): the face
// lock in every style, plus how to read the reference face in filmed styles; "" for non-people.
func filmFaceLine(b *filmBrief, el *models.FilmElement, n int) string {
	if !filmHumanCharacter(el) {
		return ""
	}
	var parts []string
	switch filmFaceSource(b, el) {
	case filmFacePortrait:
		parts = append(parts, fmt.Sprintf("Face: exactly the face in Image %d, the same person in every frame.", n))
	case filmFaceStylized:
		parts = append(parts, fmt.Sprintf("Face: the face in Image %d is painted on purpose; keep its exact facial structure (face shape, eyes, brows, nose, lips, jawline, marks) and render it as a real person with natural skin.", n))
	}
	if lock := strings.TrimSpace(el.FaceLock); lock != "" {
		parts = append(parts, "Face (identical in every shot): "+lock+". "+filmAgeGuard)
	}
	if outfit := strings.TrimSpace(el.OutfitLock); outfit != "" {
		parts = append(parts, fmt.Sprintf("Outfit (only %s wears it, exactly as in Image %d): %s.", filmCharacterName(el), n, outfit))
	}
	return strings.Join(parts, " ")
}

// filmFaceLockLine is the face and outfit sentence of a person in prompts without its own
// reference image (continuations): only the fixed descriptions.
func filmFaceLockLine(b *filmBrief, el *models.FilmElement) string {
	if !filmHumanCharacter(el) {
		return ""
	}
	out := ""
	if lock := strings.TrimSpace(el.FaceLock); lock != "" {
		out += " Face (identical in every shot): " + lock + ". " + filmAgeGuard
	}
	if outfit := strings.TrimSpace(el.OutfitLock); outfit != "" {
		out += " Outfit (only " + filmCharacterName(el) + " wears it): " + outfit + "."
	}
	return out
}

// filmWardrobeLine pins who wears what when two or more people with an outfit lock share a shot:
// faceless references look alike, and the video model otherwise trades their clothes.
func filmWardrobeLine(people []*models.FilmElement) string {
	var each []string
	for _, el := range people {
		if el != nil && filmHumanCharacter(el) && strings.TrimSpace(el.OutfitLock) != "" {
			each = append(each, filmCharacterName(el)+" wears "+directorTruncate(strings.TrimSpace(el.OutfitLock), 120))
		}
	}
	if len(each) < 2 {
		return ""
	}
	return "[Wardrobe] Each person wears only their own outfit in every frame; never swap, share or mix clothing between people: " + strings.Join(each, "; ") + ".\n"
}

// filmLeadRecipe is the recipe the lead describes: stylized only when a cast reference really is
// stylized (references prepared before the recipe changed stay faceless).
func filmLeadRecipe(b *filmBrief) string {
	if b.FaceRecipe != filmFaceStylized {
		return b.FaceRecipe
	}
	for _, el := range b.Cast {
		if filmFaceSource(b, el) == filmFaceStylized {
			return filmFaceStylized
		}
	}
	return ""
}

// filmFilmedFaceSentence replaces the faceless sentence of filmFilmedLead for the other recipes.
func filmFilmedFaceSentence(recipe string) string {
	switch recipe {
	case filmFacePortrait:
		return "Reference images of people show their real face, hair, body and costume: keep each face exactly. "
	case filmFaceStylized:
		return "Reference images of people are costume and body references whose faces are painted on purpose: keep each face's structure and render faces, skin and hair photorealistically; never copy the painted look into the video. "
	}
	return filmFilmedFacelessSentence
}

// describeFace reads the face and outfit of a portrait into fixed descriptions (FaceLock,
// OutfitLock). Describers without DescribeCasting give one paragraph: it becomes the face lock.
func (f *FilmFacade) describeFace(c context.Context, key string) (string, string, error) {
	if f.options.FaceDescriber == nil || f.options.ImageFetch == nil || f.storage == nil {
		return "", "", nil
	}
	u, _, e := f.storage.SignedURL(c, key, 10*time.Minute)
	if e != nil {
		return "", "", fmt.Errorf("sign portrait: %w", e)
	}
	data, mime, e := f.options.ImageFetch(c, u)
	if e != nil {
		return "", "", fmt.Errorf("fetch portrait: %w", e)
	}
	var text string
	if d, ok := f.options.FaceDescriber.(filmCastingReader); ok {
		text, e = d.DescribeCasting(c, f.options.AnalysisModel, data, mime)
	} else {
		text, e = f.options.FaceDescriber.DescribeImage(c, f.options.AnalysisModel, data, mime)
	}
	if e != nil {
		return "", "", e
	}
	face, outfit := filmParseCasting(text)
	if face == "" {
		return "", "", errors.New("empty face description")
	}
	return face, outfit, nil
}

// filmParseCasting splits a "FACE: ...\nOUTFIT: ..." reply; text without the labels is all face.
func filmParseCasting(text string) (string, string) {
	clean := func(s string, max int) string {
		return directorTruncate(strings.TrimSuffix(strings.TrimSpace(strings.Join(strings.Fields(s), " ")), "."), max)
	}
	var face, outfit string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "*"))
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "FACE:"):
			face = line[len("FACE:"):]
		case strings.HasPrefix(upper, "OUTFIT:"):
			outfit = line[len("OUTFIT:"):]
		}
	}
	if face == "" && outfit == "" {
		face = text
	}
	return clean(face, filmFaceLockMax), clean(outfit, filmOutfitLockMax)
}

// filmCastingReader is a describer that returns separate face and outfit lines.
type filmCastingReader interface {
	DescribeCasting(ctx context.Context, model string, image []byte, mime string) (string, error)
}

// filmNeedsLock reports whether a person still needs its looks read: no face lock, or no outfit
// lock while the describer can give one.
func (f *FilmFacade) filmNeedsLock(el *models.FilmElement) bool {
	if el == nil || !filmHumanCharacter(el) || filmString(el.ImageKey) == "" {
		return false
	}
	if el.FaceLock == "" {
		return true
	}
	_, outfits := f.options.FaceDescriber.(filmCastingReader)
	return outfits && el.OutfitLock == ""
}

// lockShotFaces gives every person in a shot (and everyone its text names as @name) a face and
// outfit lock read from its portrait, for people whose image came from the library or was made
// before locks existed. Without a describer the shot goes ahead unlocked; a failed read stops the
// request so no shot is made without it.
func (f *FilmFacade) lockShotFaces(c context.Context, projectID, shotID, user string) error {
	if f.options.FaceDescriber == nil || f.options.ImageFetch == nil || f.storage == nil {
		return nil
	}
	_, s, ep, e := f.store.Episode(c, projectID, user)
	if e != nil || s == nil || ep == nil {
		return nil // the request itself reports a missing episode
	}
	d, e := filmDecode(ep)
	if e != nil {
		return nil
	}
	i, sh := filmFindShot(&d, shotID)
	if sh == nil {
		return nil
	}
	elements, e := f.store.Elements(c, s.ID.String(), user)
	if e != nil {
		return e
	}
	byID := filmElementMap(elements)
	ids := append(append([]string{}, sh.CharacterIDs...), filmMentionedCharacters(filmShotMentionText(sh), byID)...)
	if sh.Transition == "continue" && i > 0 {
		ids = append(ids, d.Shots[i-1].CharacterIDs...)
	}
	done := map[string]bool{}
	for _, id := range ids {
		el := byID[id]
		if done[id] || !f.filmNeedsLock(el) {
			continue
		}
		done[id] = true
		face, outfit, e := f.describeFace(c, *el.ImageKey)
		if e == nil && face == "" {
			e = errors.New("empty face description")
		}
		if e == nil {
			e = f.store.SetFaceLock(c, id, user, *el.ImageKey, face, outfit)
		}
		if e != nil {
			log.Printf("film: project=%s shot=%s element=%s face lock failed: %v", projectID, shotID, id, e)
			return &DirectorError{Status: 503, Code: "FACE_LOCK_FAILED", Message: "เตรียมข้อมูลหน้าและชุดของตัวละคร “" + el.Name + "” ไม่สำเร็จ กรุณาลองใหม่"}
		}
	}
	return nil
}

// prepared is filmPrepared under the configured recipe: a painted-face (stylized) reference only
// counts while the stylized recipe is on. Otherwise it leaked its painted look into the video, so
// the person must be prepared again (a faceless reference, from the same portrait).
func (f *FilmFacade) prepared(el *models.FilmElement, filmed bool) bool {
	return filmPrepared(el, filmed) && !filmStaleStylized(el, filmed, filmFaceRecipe(f.options.FaceRecipe))
}

// filmStaleStylized: a filmed person whose stored reference is stylized while the recipe is not.
func filmStaleStylized(el *models.FilmElement, filmed bool, recipe string) bool {
	return filmed && filmHumanCharacter(el) && recipe != filmFaceStylized && strings.Contains(filmString(el.SyntheticKey), filmStylizedCastingSuffix)
}
