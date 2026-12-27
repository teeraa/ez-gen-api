package facade

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/characterdesign"
	"github.com/ez-gen/ez-gen-api/apps/services/promptcompiler"
)

// Film prompt builders. They call Director's read-only helpers (style terms, integrity rules,
// filmed neutralizer) but never change Director prompts.

const filmFilmedLead = "Live-action feature-film footage, indistinguishable from a real movie shot on a cinema camera with spherical prime lenses: " +
	"shallow depth of field with natural focus fall-off, motivated light from real sources (window daylight, practical lamps, overcast sky) with soft shadows and dark corners, " +
	"muted low-saturation color grade with lifted blacks and gentle highlight roll-off, fine 35mm film grain, natural skin texture true to each person's age (young faces keep smooth youthful skin), real lived-in fabrics and sets, restrained naturalistic acting. " +
	filmFilmedFacelessSentence +
	filmFilmedRefsSentence

// filmFilmedFacelessSentence is the face sentence of filmFilmedLead (faceless person references).
const filmFilmedFacelessSentence = "Reference images of people are costume and body references whose faces are hidden on purpose: render every face, skin and hair photorealistically from the character descriptions; never copy blur, gray or featureless surfaces into the video. "

const filmFilmedRefsSentence = "Reference images show identity, costume and place only: do not copy their pose, framing, plain backdrop or flat studio lighting."

// filmPhysics keeps motion and physical interaction coherent in every clip of every style.
const filmPhysics = "[Physics & Motion Consistency] Maintain coherent physical interactions and visually believable motion throughout the entire clip. " +
	"Motion: continuous movement, consistent direction, natural acceleration, deceleration and momentum. " +
	"Object interaction: objects keep consistent spatial relationships; contact, collision and physical reactions are coherent. " +
	"Gravity and weight: believable weight distribution, gravity, balance and body mechanics unless the scene intentionally overrides them with supernatural forces. " +
	"Cause and effect: every major action produces visually consistent consequences in the surroundings. " +
	"Environment: consistent lighting, shadows, reflections, particles and environmental reactions. " +
	"Temporal consistency: no sudden position changes, object duplication, unintended clipping, morphing or discontinuous movement. " +
	"Controlled stylization: exaggerated, supernatural or physically impossible events are allowed when the scene requires them, with coherent motion, clear causality and visual continuity. " +
	"Prioritize visual coherence and seamless motion over strict physical realism, and never unintentionally break the established rules of the scene."

// filmSlowMotion finds a shot written to change playback speed on purpose (slow motion, a speed
// ramp, time-lapse); only such a shot leaves real time.
var filmSlowMotion = regexp.MustCompile(`(?i)slow[\s-]*mo(?:tion)?\b|\bslo-?mo\b|speed[\s-]*ramp|over-?crank|high[\s-]*speed (?:camera|shot|footage)|time[\s-]*lapse|fast[\s-]*motion|bullet[\s-]*time|สโลว์|สโลโม|ภาพช้า|ไทม์แลปส์|ไทม์แลป`)

// filmNoSlowMotion finds a speed change that is ruled out ("no slow motion", "ไม่สโลว์"): asking
// for real time names slow motion too, and must not switch real time off.
var filmNoSlowMotion = regexp.MustCompile(`(?i)\b(?:no|not|never|without|avoid|zero|instead\s+of|rather\s+than)\s+(?:any\s+|a\s+)?(?:slow[\s-]*mo(?:tion)?|slo-?mo|speed[\s-]*ramps?|time[\s-]*lapse|bullet[\s-]*time)\b|(?:ไม่|ห้าม|ไม่ใช่|ไม่เอา)\s*(?:มี|ใช้|เป็น|ให้)?\s*(?:แบบ)?\s*(?:slow[\s-]*mo(?:tion)?|สโลว์|สโลโม|ภาพช้า)`)

// filmRealTime keeps a clip at real speed: video models drift into slow motion when a shot's
// beats are shorter than its seconds, and stretch the action instead of filling the time.
const filmRealTime = "[Speed] Real time, 1x playback for the whole clip: people, animals, vehicles, water, smoke, hair and cloth move at their natural real-world pace; no slow motion, no speed ramp, no time-lapse. Actions are not stretched to fill the seconds: after a beat, people go on at normal pace with small natural business (breathing, shifting weight, glancing).\n"

// filmSpeedLine is the speed instruction of a shot: real time unless its text asks for another speed.
func filmSpeedLine(sh *filmShot) string {
	text := sh.Action + " " + sh.Camera
	for _, c := range sh.Cuts {
		text += " " + c.Action + " " + c.Camera
	}
	if filmSlowMotion.MatchString(filmNoSlowMotion.ReplaceAllString(text, " ")) {
		return ""
	}
	return filmRealTime
}

// filmFilmedAvoid lists the looks that give generated live action away; it closes filmed prompts.
const filmFilmedAvoid = "Avoid: centered symmetrical framing, head-on frontal camera angles, people staring into the lens, glossy HDR or over-sharpened look, plastic or airbrushed skin, saturated teal-and-orange, flat even lighting, deep focus everywhere, CG or video-game look, posed frozen people, slow-motion or floaty fighting, held sword-locks, fighters gliding or sliding toward each other, a pose held before a cut, synthetic or echoing metal clangs, a centred frontal close-up posing in front of a scenic backdrop, a smirk or stare into the lens."

type filmBrief struct {
	Shot *filmShot
	// InFrame are characters visible in the previous shot's last frame who are not in this shot's
	// cast; a continuation starts on that frame, so they must be named or the model invents roles.
	InFrame  []*models.FilmElement
	Cast     []*models.FilmElement
	Location *models.FilmElement
	Props    []*models.FilmElement
	Style    string
	Filmed   bool
	// Dubbed are speakers whose lines are dubbed with their bound voice after the clip returns.
	Dubbed map[string]bool
	// AudioRef: the dubbed lines are sent as reference audio ("audio 1") so lips follow them.
	AudioRef bool
	// Native (with AudioRef): each speaker's audio is only a voice sample; the provider speaks the
	// lines itself and its audio is kept.
	Native bool
	// Guide (a continued shot with dubbed lines): no audio can be sent next to the first frame, so the
	// provider says the lines itself and the dub is laid on its speech; lips then form the real words.
	Guide bool
	// Scene is the bible entry of the shot's scene (nil when the episode has none).
	Scene *filmScene
	// After is how the previous shot of the scene ended, for an angle cut.
	After string
	// Positions is the latest blocking written earlier in the same scene, for an angle cut: where
	// everyone is in the room before this shot starts.
	Positions string
	// Provider is the video provider model, for model-specific dialogue syntax (Seedance 2.5 reads
	// Thai lines as {Thai: "..."}, as the สร้างวิดีโอ menu sends them).
	Provider string
	// FaceRecipe is the face recipe of person references in filmed styles ("" = faceless).
	FaceRecipe string
	// Squeeze (0-3) shortens every free text in the prompt (filmText) so a shot with long
	// directions still fits the prompt limit; 0 leaves the text as written. Dialogue is never cut.
	Squeeze int
}

// filmSqueezeMax is the last squeeze level tried before a shot is refused as too long.
const filmSqueezeMax = 3

// filmSqueezeBudget is the longest one free text may be at a squeeze level: 800, 400, 200 runes.
func filmSqueezeBudget(level int) int { return max(160, 1600>>level) }

// filmThaiLine writes a native-speech line the way the provider understands Thai best.
func filmThaiLine(b *filmBrief, line string) string {
	if b.Provider == promptcompiler.ThaiDialogueModel && promptcompiler.PredominantlyThai(line) {
		quoted, _ := json.Marshal(line)
		return "{Thai: " + string(quoted) + "}"
	}
	return "in Thai: \"" + line + "\""
}

// filmNativeSpeakers lists dubbed speakers in order of their first line: speaker n uses audio n.
func filmNativeSpeakers(sh *filmShot, dubbed map[string]bool) []string {
	out, seen := []string{}, map[string]bool{}
	for _, l := range sh.Dialogue {
		if dubbed[l.SpeakerID] && !seen[l.SpeakerID] {
			seen[l.SpeakerID] = true
			out = append(out, l.SpeakerID)
		}
	}
	return out
}

// filmText removes art-style words from user text in realistic/cinematic mode (same rule as Director).
func filmText(b *filmBrief, s string) string {
	s = strings.TrimSpace(s)
	if b.Filmed {
		s = strings.TrimSpace(directorFilmedNeutralize(s))
	}
	if b.Squeeze > 0 {
		s = directorTruncate(s, filmSqueezeBudget(b.Squeeze))
	}
	return s
}

func filmStyleLine(b *filmBrief) string {
	if b.Filmed {
		if recipe := filmLeadRecipe(b); recipe != "" {
			return strings.Replace(filmFilmedLead, filmFilmedFacelessSentence, filmFilmedFaceSentence(recipe), 1)
		}
		return filmFilmedLead
	}
	line := fmt.Sprintf("Art style (mandatory for the whole clip, overrides the rendering of any reference image): %s.", directorStyle(&dto.DirectorProject{Style: b.Style}))
	if b.Style == "anime" {
		line += " " + filmAnimeMotion
	}
	return line
}

// filmAnimeMotion keeps anime clips moving like a theatrical anime film instead of a still
// illustration slowly zoomed: the video model otherwise animates an anime frame stiffly.
const filmAnimeMotion = "Animation: fluid theatrical anime motion at full frame rate with smooth in-betweens, never a frozen frame or a slow zoom on a still image; hair, clothing, light and particles keep moving; the scene has layered 2.5D depth (foreground elements, characters, painted background, with parallax when the camera moves); sparks, glows, light trails, water and fire are hand-drawn anime effects animation with bloom; line art stays crisp and faces stay on-model in motion, no smeared or melting features."

func filmCharacterName(el *models.FilmElement) string { return "@" + el.Name }

// filmReferences lists the reference images in prompt order: characters, location, props.
func filmReferences(b *filmBrief) []filmRef {
	refs := []filmRef{}
	for _, el := range b.Cast {
		refs = append(refs, filmRef{Key: filmCastReferenceKey(b, el), Label: filmCharacterName(el)})
	}
	if b.Location != nil {
		refs = append(refs, filmRef{Key: filmReferenceKey(b.Location, b.Filmed), Label: "#" + b.Location.Name})
	}
	for _, el := range b.Props {
		refs = append(refs, filmRef{Key: filmReferenceKey(el, b.Filmed), Label: el.Name})
	}
	return refs
}

// filmLockedCamera pins the framing of a shot written as a static camera: video models otherwise
// add a slow push in or drift on their own.
const filmLockedCamera = "Camera locked off on a tripod for the whole shot: no zoom, no push in or pull out, no dolly, pan, tilt, orbit or handheld drift; the framing stays exactly the same from the first frame to the last, only the people and things in the scene move."

// filmStaticCamera reports whether a shot's camera line asks for a fixed camera.
func filmStaticCamera(camera string) bool {
	c := strings.ToLower(camera)
	return strings.Contains(c, "static") || strings.Contains(c, "locked-off") || strings.Contains(c, "locked off") || strings.Contains(c, "tripod")
}

// filmSequence writes a multi-shot clip: its numbered shots joined by hard cuts at real speed, so
// a trailer, fight or montage cuts every 1-3 s inside one generated clip.
func filmSequence(b *filmBrief) string {
	var w strings.Builder
	cuts := b.Shot.Cuts
	timed, hard := filmCutsTimed(cuts), filmHardCuts(cuts)
	length := "each shot about the same length"
	if timed {
		length = "each shot exactly at the seconds given"
	}
	if hard == 1 {
		when := "spread over the whole clip"
		if timed {
			when = "at the seconds given"
		}
		fmt.Fprintf(&w, "TIMELINE (follow exactly, in this order): one continuous shot with the same camera throughout and no cuts; the beats below happen %s, each flowing into the next at real speed with no slow motion, no pause and no held pose.\n", when)
	} else {
		fmt.Fprintf(&w, "MULTI-SHOT SEQUENCE (follow exactly, in this order): hard cuts between the shots below inside this one clip, %s, real speed with no slow motion; every cut lands in the middle of a movement, never after a held pose. Each shot shows only what it describes.\n", length)
	}
	n := 0
	for i, c := range cuts {
		cam := filmText(b, c.Camera)
		if i == 0 && cam == "" {
			cam = filmText(b, b.Shot.Camera)
		}
		var label string
		switch {
		case hard == 1:
			label = fmt.Sprintf("Beat %d", i+1)
		case i == 0 || !c.Same:
			n++
			label = fmt.Sprintf("Shot %d", n)
			if i > 0 {
				label += " (hard cut)"
			}
		default:
			label = fmt.Sprintf("Shot %d continues (same camera, no cut)", n)
		}
		if timed {
			label += fmt.Sprintf(" [%s-%s s]", filmSecs(c.From), filmSecs(c.To))
		}
		lock := ""
		if cam != "" && filmStillCamera(cam) {
			lock = " Camera locked off for this shot."
		}
		lock += filmSidesLabel(b, c.Camera)
		fmt.Fprintf(&w, "%s: %s %s%s\n", label, cam, filmText(b, c.Action), lock)
	}
	if hard > 1 {
		w.WriteString(filmOneMoment)
	}
	switch {
	case hard > 1 && filmStillSequence(b.Shot):
		w.WriteString(filmLockedSetups + "\n")
	case !filmShotAsksPushIn(b.Shot):
		w.WriteString(filmNoPushIn + "\n")
	}
	return w.String()
}

// filmShotLead puts the camera first in every style: the model weights the start of the prompt
// most, and frontal reference images otherwise pull every shot to a head-on portrait in front of
// the location picture (anime shots came out as cut-outs on a fixed backdrop).
func filmShotLead(b *filmBrief) string {
	if len(b.Shot.Cuts) > 0 {
		return filmSequence(b)
	}
	cam := filmText(b, b.Shot.Camera)
	if cam == "" {
		return "CAMERA: " + filmLockedCamera + "\n"
	}
	lock := ""
	if filmStillCamera(cam) {
		lock = " " + filmLockedCamera
	} else if !b.Filmed && b.Style == "anime" {
		lock = " " + filmAnimeParallax
	}
	if !filmStillCamera(cam) && !filmShotAsksPushIn(b.Shot) {
		lock += " " + filmNoPushIn
	}
	if lock != "" && !strings.HasSuffix(cam, ".") {
		cam += "."
	}
	return "SHOT (follow exactly): " + cam + lock + " Keep this camera position and angle even though the reference images face the camera; faces are seen from the angle written here, not head-on, and the place is seen from this camera, not from the angle of its reference image.\n"
}

// filmAnimeParallax makes a moving anime camera travel through the set: without it the model
// keeps the painted background fixed and slides the characters over it like paper cut-outs.
const filmAnimeParallax = "The camera really travels: the background is re-drawn for every frame of the move with multi-layer parallax, foreground debris, rain or sparks rushing past fastest, middle-ground set pieces sliding slower and the far background slowest; the background never stays fixed behind the characters."

// filmAnimeAvoid closes anime prompts: the end of the prompt is weighted heavily, and these are
// the failures of generated anime action (frozen key pose, cut-out sliding, dead background).
const filmAnimeAvoid = "Avoid: a still illustration panned or zoomed, a character frozen in one pose for the whole clip, figures sliding across the frame as flat paper cut-outs, a fixed background behind a moving camera, a weapon or limb that stays rigid while the body moves, a pose held before or after the action, characters floating above the ground without contact shadows, lighting on the characters that does not match the scene."

// filmStaging puts the cast inside the location: reference images are a front-facing identity
// sheet and one view of the place, and without this the model pastes the figures, facing the
// lens, in front of the location picture used as a flat backdrop.
const filmStaging = "[Staging] The characters are inside the location, not pasted in front of a backdrop: they stand on its ground at the right scale and perspective for this camera, the scene's light and rim light fall on them, they cast shadows, and parts of the set, rain, smoke or effects can pass in front of them. The background is rendered for this camera angle with real depth (foreground, middle ground, far background) and moves with the camera; never the location reference picture used as a flat, fixed backdrop. Character reference images give identity and costume only; their front-facing standing pose is not the pose in this shot.\n"

// filmSpeechStyle keeps dubbed speech looking filmed rather than generated: the video model
// otherwise opens the mouth wide on every syllable, turns hidden speakers to the lens and stages
// entrances or laughs while the line plays (the dub starts about half a second into the clip).
const filmSpeechStyle = `- Speech looks like a restrained film actor talking quietly: lips part only slightly (a few millimetres), the jaw barely moves, teeth mostly hidden, mouth shapes small and soft like natural everyday conversation; no wide-open mouth, no exaggerated vowel shapes, no over-enunciation, no chewing or flapping motion, no big smile or laugh while talking, even when the voice is loud or excited.
- Every speaker is already in place and in frame in the first frame and starts talking within the first second: no entrance, walk-in, turn toward the camera, eating, drinking or laughing during their line; such actions happen only after the line ends.
- A speaker framed from behind, in profile or as the out-of-focus foreground shoulder stays exactly that way for the whole shot: never turn or move them to show their mouth to the camera.
`

// filmBlockingLines states where everyone is and how, near the top of the prompt: references are
// standing identity photos, and without it the model re-stages each cut (sides swap, a seated
// character stands up).
func filmBlockingLines(b *filmBrief) string {
	blocking := filmText(b, b.Shot.Blocking)
	if blocking == "" || len(b.Cast) == 0 {
		return ""
	}
	return "[Blocking] Keep these frame sides, postures and facing directions for the whole clip unless the action below changes them: " + blocking + "\nCharacter reference images are standing identity photos only: each character's posture and place in frame are the ones written in [Blocking], not the reference pose.\n"
}

// filmSpokenOnly closes every list of lines the video model voices itself: the model reads any
// text near a line aloud, and spoke an English delivery note ("Firm, low growl, ...") before the
// Thai line when the note sat in brackets beside it.
const filmSpokenOnly = "- The only words anyone speaks are the Thai lines inside the quotation marks, word for word. Every other word in this prompt, including all English text and every acting direction, is silent direction: never say it aloud. No English speech, no narration, no extra words before, between or after the lines; speech starts directly on the first Thai word.\n"

// filmSilentDirection writes a line's delivery note under it, marked as acting only.
func filmSilentDirection(b *filmBrief, w *strings.Builder, indent string, l filmLine) {
	if d := filmText(b, l.Delivery); d != "" {
		fmt.Fprintf(w, "%sActing direction for this line (performed, never spoken aloud): %s\n", indent, d)
	}
}

func filmPerformance(b *filmBrief, w *strings.Builder) {
	sh := b.Shot
	fmt.Fprintf(w, "Action: %s\n", filmText(b, sh.Action))
	names := map[string]string{}
	for _, el := range b.Cast {
		names[el.ID.String()] = filmCharacterName(el)
	}
	spoke := map[string]bool{}
	if len(sh.Dialogue) > 0 || sh.Audio != "" {
		w.WriteString("[AUDIO]:\n")
	}
	if b.AudioRef && b.Native && len(b.Dubbed) > 0 {
		// Native speech: the provider voices the lines itself, so lips and words come from one model.
		for n, id := range filmNativeSpeakers(sh, b.Dubbed) {
			fmt.Fprintf(w, "- Audio %d is only a voice sample of %s: %s speaks with exactly this voice timbre, age and accent; do not play Audio %d itself.\n", n+1, names[id], names[id], n+1)
		}
		w.WriteString("- Generate the dialogue as natural spoken Thai with clear native Thai pronunciation at a natural unhurried pace, strictly as written, in this order, with no added, removed or repeated words; each speaker's lips match their own words:\n")
		n := 0
		for _, l := range sh.Dialogue {
			if !b.Dubbed[l.SpeakerID] {
				continue
			}
			n++
			spoke[l.SpeakerID] = true
			when := ""
			if l.At > 0 {
				when = fmt.Sprintf(" (starting at %.1f s)", l.At)
			}
			fmt.Fprintf(w, "  %d. %s%s says %s\n", n, names[l.SpeakerID], when, filmThaiLine(b, l.Line))
			filmSilentDirection(b, w, "     ", l)
		}
		w.WriteString(filmSpokenOnly)
		w.WriteString("- Facial expression and body language match the emotion of each line. No background music, no subtitles.\n")
	} else if b.AudioRef && len(b.Dubbed) > 0 {
		// Voice-first: audio 1 already holds every dubbed line at its time; the picture performs it.
		w.WriteString("- Audio 1 is the finished dialogue track of this shot. Lip-sync to audio 1: each speaker's lips move only while their own line plays in audio 1 and rest closed in the silences. Lines in audio 1, in order:\n")
		n := 0
		for _, l := range sh.Dialogue {
			if !b.Dubbed[l.SpeakerID] {
				continue
			}
			n++
			spoke[l.SpeakerID] = true
			delivery := ""
			if l.Delivery != "" {
				delivery = " (" + filmText(b, l.Delivery) + ")"
			}
			// The words are never written here: the model speaks any quoted line itself, at its own
			// time, and that speech would play beside the dub.
			fmt.Fprintf(w, "  %d. %s moves their lips to line %d of audio 1%s\n", n, names[l.SpeakerID], n, delivery)
		}
		w.WriteString("- Facial expression and body language match the emotion heard in audio 1. Nobody in the clip says any words aloud: the voices come only from audio 1, added in editing.\n")
		w.WriteString("- The clip's own sound is only the scene's natural ambience and sound effects (room tone, weather, footsteps, objects, movement); no speech, voices, breathing lines, singing, humming or music: audio 1 is added in editing.\n")
	}
	guided := b.Guide && !b.AudioRef && len(b.Dubbed) > 0
	if guided {
		w.WriteString("- The speakers really say their lines aloud in clear natural Thai, strictly as written, in this order, each word articulated by that speaker's own lips, with no added, removed or repeated words:\n")
		n := 0
		for _, l := range sh.Dialogue {
			if !b.Dubbed[l.SpeakerID] {
				continue
			}
			n++
			spoke[l.SpeakerID] = true
			when := ""
			if l.At > 0 {
				when = fmt.Sprintf(" (starting at %.1f s)", l.At)
			}
			fmt.Fprintf(w, "  %d. %s%s says %s\n", n, names[l.SpeakerID], when, filmThaiLine(b, l.Line))
			filmSilentDirection(b, w, "     ", l)
		}
		w.WriteString(filmSpokenOnly)
		w.WriteString("- Under the voices only the scene's natural ambience and sound effects; no music, no singing, no other voices.\n")
	}
	if len(b.Dubbed) > 0 {
		w.WriteString(filmSpeechStyle)
	}
	voiced := false
	for _, l := range sh.Dialogue {
		if (b.AudioRef || guided) && b.Dubbed[l.SpeakerID] {
			continue
		}
		spoke[l.SpeakerID] = true
		if b.Dubbed[l.SpeakerID] {
			// The voice is added in post, so only the performance is generated here.
			delivery := ""
			if l.Delivery != "" {
				delivery = ", " + filmText(b, l.Delivery)
			}
			fmt.Fprintf(w, "- %s says in Thai%s: \"%s\" — lips move subtly with the words, but this line is dubbed later: generate NO voice for %s.\n", names[l.SpeakerID], delivery, l.Line, names[l.SpeakerID])
			continue
		}
		fmt.Fprintf(w, "- %s speaks in Thai: \"%s\"\n", names[l.SpeakerID], l.Line)
		filmSilentDirection(b, w, "  ", l)
		voiced = true
	}
	if voiced {
		w.WriteString(filmSpokenOnly)
	}
	if len(b.Dubbed) > 0 && !b.AudioRef && !guided {
		w.WriteString("- Audio contains only ambience, sound effects and music for the dubbed lines; no audible human speech from dubbed characters.\n")
	}
	if len(sh.Dialogue) > 0 {
		for _, el := range b.Cast {
			if !spoke[el.ID.String()] {
				fmt.Fprintf(w, "- No speech from %s.\n", filmCharacterName(el))
			}
		}
	}
	if audio := filmText(b, sh.Audio); audio != "" {
		fmt.Fprintf(w, "- Sound: %s\n", audio)
	}
	if len(sh.Dialogue) == 0 {
		w.WriteString("No spoken dialogue.\n")
	}
	holds := filmHoldsObject(sh)
	if len(b.Props) > 0 || holds {
		w.WriteString(directorObjectIntegrity + "\n")
	}
	if holds && len(b.Cast) > 0 {
		w.WriteString(filmHeldObjects + "\n")
	}
	if len(b.Cast) > 0 && filmShowsHands(sh) {
		w.WriteString(filmHandIntegrity)
	}
	if len(b.Cast) > 0 {
		w.WriteString(directorFaceIntegrity + "\n")
	}
	if len(b.Cast) > 0 {
		w.WriteString("[Continuity] Keep every character's identity, face, hairstyle, outfit, relative height, place in the room, frame side and posture consistent with [Blocking] and the references; no added or missing characters, and nobody jumps to another place: a person who changes place walks there on screen.\n")
	}
	w.WriteString(filmPhysics + "\n")
	w.WriteString(filmSpeedLine(sh))
	if b.Filmed {
		w.WriteString(filmFilmedAvoid + "\n")
	} else if b.Style == "anime" {
		w.WriteString(filmAnimeAvoid + "\n")
	}
	if len(sh.Dialogue) > 0 {
		w.WriteString(filmMouthEnd)
	}
	w.WriteString(filmClipEnd(sh))
}

// filmMouthEnd repeats the mouth rule at the end of a dialogue prompt, where the model weights
// instructions most: generated speakers otherwise open their mouths wide on every syllable.
const filmMouthEnd = "Talking mouths move small and natural, lips barely parting, never wide open; closed when not speaking.\n"

// filmClipEnd closes a video prompt. A multi-shot clip must not end on "single continuous shot":
// the model obeys the last instruction and renders the whole sequence as one take.
func filmClipEnd(sh *filmShot) string {
	if n := filmHardCuts(sh.Cuts); n > 1 {
		return fmt.Sprintf("Edited as %d separate shots with a hard cut between each, exactly as the numbered MULTI-SHOT SEQUENCE: every shot changes framing (shot size and angle) from the one before it; never one continuous take. No text overlays, no subtitles, no watermarks, no readable writing anywhere in the frame.", n)
	}
	return "Single continuous shot, no scene cuts, no text overlays, no subtitles, no watermarks, no readable writing anywhere in the frame (signs, screens, paper and labels show no legible letters)."
}

// filmReferencePrompt builds a reference-to-video prompt: every reference image is labelled with
// the element it shows, then the shot's action, camera and audio.
func filmReferencePrompt(b *filmBrief) string {
	var w strings.Builder
	w.WriteString(filmShotLead(b))
	if filmCrossesWall(b) {
		w.WriteString(filmSidesLine)
	}
	w.WriteString(filmBlockingLines(b))
	w.WriteString(filmSceneLines(b))
	w.WriteString(filmStyleLine(b) + "\n")
	n := 0
	w.WriteString("Reference images (each one is bound to one subject below; use from it only what its line says):\n")
	for _, el := range b.Cast {
		n++
		if !filmHumanCharacter(el) {
			fmt.Fprintf(&w, "- %s corresponds to Image %d, the %s: %s. Use only its species, body, markings and colors; do not use the image background or its pose. Appears exactly once. %s\n", filmCharacterName(el), n, filmSubjectNoun(filmSubjectOf(el)), directorTruncate(filmText(b, el.Spec), 600), filmNonHumanCastLine(el))
			continue
		}
		face := filmFaceLine(b, el, n)
		if face != "" {
			face += " "
		}
		fmt.Fprintf(&w, "- %s corresponds to Image %d: %s%s. Use only the appearance (face, hair, body) and clothing, the same in every frame; do not use the image background or its standing pose. Appears exactly once.\n", filmCharacterName(el), n, face, directorTruncate(filmText(b, el.Spec), filmSpecBudget(face)))
	}
	w.WriteString(filmWardrobeLine(b.Cast))
	if el := b.Location; el != nil {
		n++
		fmt.Fprintf(&w, "- The scene #%s corresponds to Image %d: %s. Use only the spatial layout, architecture, materials and lighting; do not use the people in the image. The whole clip takes place here, seen from this shot's camera position and distance (another side, height or a closer part of the place as the camera dictates), not from the picture's viewpoint.\n", el.Name, n, directorTruncate(filmText(b, el.Spec), 500))
	}
	for _, el := range b.Props {
		n++
		fmt.Fprintf(&w, "- The prop %s corresponds to Image %d: %s. Use only the structure, material, color and size; do not use the image background.\n", el.Name, n, directorTruncate(filmText(b, el.Spec), 300))
	}
	if len(b.Cast) > 0 {
		w.WriteString("Do not add other main characters.\n")
		if b.Location != nil {
			w.WriteString(filmStagingLine(b))
		}
	}
	filmPerformance(b, &w)
	return w.String()
}

// filmContinuePrompt starts on the previous clip's last frame (first_frame), so references are
// given as text only: the provider cannot mix first-frame and reference images.
func filmContinuePrompt(b *filmBrief) string {
	var w strings.Builder
	if filmHardCuts(b.Shot.Cuts) > 1 {
		w.WriteString("Image 1 is the exact first frame of this clip and the final frame of the previous shot: the first shot of the sequence below starts on it unchanged and continues its motion; after that, hard-cut to each next shot as written.\n")
	} else {
		w.WriteString("Image 1 is the exact first frame of this clip and the final frame of the previous shot: start on it unchanged and continue its motion naturally, without a jump, reset or new establishing shot. Never mirror or flip the frame: everyone stays on the same side and faces the same way, at the same camera distance and lens. Keep the camera's existing direction and speed constant from the first frame (no ease-in, no stop, no new camera move), unless the camera line below says static.\n")
	}
	w.WriteString(filmShotLead(b))
	if filmCrossesWall(b) {
		w.WriteString(filmSidesLine)
	}
	w.WriteString(filmBlockingLines(b))
	w.WriteString(filmSceneLines(b))
	w.WriteString(filmStyleLine(b) + "\n")
	for _, el := range b.Cast {
		if !filmHumanCharacter(el) {
			fmt.Fprintf(&w, "Character %s: %s. Keep the species, markings and colors visible in Image 1. %s\n", filmCharacterName(el), directorTruncate(filmText(b, el.Spec), 600), filmNonHumanCastLine(el))
			continue
		}
		fmt.Fprintf(&w, "Character %s: %s. Keep the identity and outfit visible in Image 1.%s\n", filmCharacterName(el), directorTruncate(filmText(b, el.Spec), 600), filmFaceLockLine(b, el))
	}
	for _, el := range b.InFrame {
		fmt.Fprintf(&w, "%s is also in Image 1: %s. Same person, same side of the frame and same posture as before; this character stays in the background or leaves frame and never fights or swaps roles with the listed characters.\n", filmCharacterName(el), directorTruncate(filmText(b, el.Spec), 300))
	}
	w.WriteString(filmWardrobeLine(append(append([]*models.FilmElement{}, b.Cast...), b.InFrame...)))
	if el := b.Location; el != nil {
		fmt.Fprintf(&w, "Location #%s: %s.\n", el.Name, directorTruncate(filmText(b, el.Spec), 500))
	}
	for _, el := range b.Props {
		fmt.Fprintf(&w, "Prop %s: %s.\n", el.Name, directorTruncate(filmText(b, el.Spec), 300))
	}
	filmPerformance(b, &w)
	return w.String()
}

// filmPromptRuneLimit is the film menu's own prompt budget, above the shared
// promptcompiler.VideoPromptRuneLimit (16000): a film shot carries the scene bible, blocking,
// timed sub-shots and every reference's description. It is still an application limit, not a
// documented provider one; a prompt the provider refuses fails the job like any provider error.
const filmPromptRuneLimit = 24000

func filmValidatePrompt(p string) error {
	if utf8.RuneCountInString(p) > filmPromptRuneLimit {
		return promptcompiler.ErrPromptBudget
	}
	return nil
}

// filmElementPrompt is the reference image prompt of one element.
func filmElementPrompt(in filmElementJob) string {
	b := &filmBrief{Style: in.Style, Filmed: in.Filmed}
	style := directorStyleTerms[in.Style]
	if style == "" {
		style = in.Style
	}
	spec := filmText(b, in.Spec)
	switch in.Kind {
	case "character":
		if in.subject() != filmSubjectHuman {
			return filmNonHumanCharacterPrompt(in, style, spec)
		}
		if in.Filmed {
			return fmt.Sprintf("Art style: %s.\nFull-body costume reference photo of %s: %s.\nOne real person standing relaxed, whole body visible from head to toe, arms slightly away from the body, face clearly visible. Plain light-gray backdrop, soft natural window light from one side, natural skin texture without retouching, real fabric with creases and wear, everyday believable clothing as described. No text, logos or watermarks.", style, in.Name, spec)
		}
		return fmt.Sprintf("Art style: %s.\nFull-body character reference of %s: %s.\nOne person only, standing in a relaxed neutral pose facing the camera, whole body visible from head to toe, arms slightly away from the body, face clearly visible. Plain light-gray studio background, soft even lighting, no props in hand unless described. No text, logos or watermarks.", style, in.Name, spec)
	case "location":
		if in.Filmed {
			// A film still, not a 3D plate: the video model copies the reference's light and texture.
			return fmt.Sprintf("Art style: %s.\nCinematic film still of the location %s: %s.\nPhotographed on location from a person's eye height with a 35mm lens, an empty moment with no people: real, slightly worn, lived-in details, motivated natural or practical light with soft shadows and dark corners, muted low-saturation grade, fine film grain, slight haze. Not a 3D render, no symmetrical one-point perspective, no neon or exposed-brick clichés unless described. No text, logos or watermarks.", style, in.Name, spec)
		}
		return fmt.Sprintf("Art style: %s.\nEstablishing reference plate of the location %s: %s.\nWide shot of the empty environment with depth and clear layout, no people, no characters, no animals in focus. Lighting and weather as described. No text, logos or watermarks.", style, in.Name, spec)
	default:
		return fmt.Sprintf("Art style: %s.\nReference image of the prop %s: %s.\nThe single object alone, centered, fully visible, plain light-gray background, soft even lighting. No hands, no people, no text, logos or watermarks. %s", style, in.Name, spec, directorObjectIntegrity)
	}
}

// filmSpecBudget is how much of a spec a cast line keeps next to its face sentence: the fixed
// face text comes first, so the spec gives way (never below 300 runes) to stay in the prompt limit.
func filmSpecBudget(face string) int {
	return max(300, 600-utf8.RuneCountInString(face))
}

// filmCastingPrompt turns a realistic character portrait into the faceless costume reference that
// the video provider accepts (Director's faceless casting rule, applied to one element).
func filmCastingPrompt(in filmElementJob) string {
	if in.Recipe == filmFaceStylized {
		return filmStylizedCastingPrompt(in)
	}
	b := &filmBrief{Style: in.Style, Filmed: true}
	return characterdesign.CompileDirectorFacelessCasting(in.Name + ": " + filmText(b, in.Spec))
}
