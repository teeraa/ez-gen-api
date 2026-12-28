package facade

import (
	"regexp"
	"strings"
)

// filmCameraRules is the camera grammar given to the film planner. Clips are generated one shot at a
// time and continuation shots start on the previous clip's last frame, so a camera move that eases
// in and out inside every shot reads as "pan, stop, new move". The rules keep moves short, single
// and consistent across a continuation chain.
const filmCameraRules = `- Camera ("camera" field): one shot size, one angle, and a STATIC camera. Static is the default for every setup and every style, long takes included: start the field, and the "camera" of every cut, with "Static locked-off", then shot size + lens + angle + who is in frame and on which side + what is behind them (for example "Static locked-off medium two-shot, 35mm, eye level, @A left, @B right under the lamp, wet road behind"). The acting carries the shot, not the camera.
- No unasked camera moves: never write a push in, pull out, zoom in or out, dolly, pan, tilt, arc, orbit, crane, drift, handheld sway or a camera that turns with someone, not even a slow or subtle one, unless the user's message or a chosen skill asks for camera movement. The one exception: when a person really travels (walks along a street, runs) a tracking shot may follow them at a constant distance, and it stops when they stop (action scenes have their own rule for the setup of a blow). A move that is allowed is a single one per shot; never combine moves, reverse them or change framing inside a shot. To get closer, wider or to the other person, hard-cut to a new static setup instead.
- One framing per setup: an "action" never describes a second camera position ("then over his shoulder..."); that is the next hard cut in "cuts", or the next shot.
- Establishing: a scene opens on at most ONE wide establishing setup of 2-3 seconds, with someone already doing something in it; never spend two setups touring the same place.
- Camera continuity inside a scene: a shot that continues from the previous shot keeps its camera: static stays static, a tracking move keeps its direction and speed.
- One set per scene: before writing a scene, fix its layout once (what stands on each side of the place, where each person is in it and how far apart they are) and keep it in every shot. The "camera" of an "angle" shot says from which side of that layout it films and what is behind the subject from there (the reverse shot of a person at the bus stop shows the road and the bus, not the shelter again). Keep every camera of the scene on the same side of the people, so whoever is screen-left stays screen-left in every shot of the scene, over-the-shoulder shots included. People and objects never change place or distance because the camera moved; a person moves only when an "action" walks them there.`

// filmNoPushIn closes the gap filmLockedCamera leaves for a camera that has a move: the video model
// otherwise adds a slow zoom, or sways and pans back and forth around the move that was written.
const filmNoPushIn = "No slow zoom in and no push in: the camera never creeps closer to the subject, and a camera that follows someone keeps its distance. Apart from the one move written here the camera is still: no panning back and forth, no zooming in and out, no drifting."

var (
	filmNegatedMove = regexp.MustCompile(`\b(no|not|never|without)\b[^.;,]*`)
	filmPushMove    = regexp.MustCompile(`\b(push(es|ing)?[- ]?(slowly |gently )?(in|into|to|toward|towards|closer|forward)|zoom(s|ing)?|(crash|dolly)[- ]zoom|(dolly|dollies|dollying|creep|creeps|creeping|move|moves|moving|close|closes|closing|ease|eases|easing|glide|glides|gliding|drift|drifts|drifting)[- ]?(slowly |gently )?(in|closer|toward|towards|forward))\b`)
	filmAnyMove     = regexp.MustCompile(`\b(pan(s|ning)?|tilt(s|ing)?|track(s|ing)?|follow(s|ing)?|handheld|hand-held|steadicam|gimbal|crane(s|ing)?|orbit(s|ing)?|arc(s|ing)?|circl(es|ing)|pull(s|ing)?[- ]?(back|out|away)|eas(es|ing) (back|out|in)|push(es|ing)?|zoom(s|ing)?|doll(y|ies|ying)|drift(s|ing)?|glid(e|es|ing)|sway(s|ing)?|rotat(es|ing)|whip|travel(s|ling|ing)?|moving|moves?|movement|turns with|rises|descends)\b`)
	filmZoomOut     = regexp.MustCompile(`\bzoom(s|ing)?[- ]?(slowly |gently )?out\b`)
)

// filmAsksPushIn reports whether a camera line asks to get closer (the user or a skill wrote it).
func filmAsksPushIn(camera string) bool {
	if strings.Contains(camera, "ซูมเข้า") || strings.Contains(camera, "ดันกล้องเข้า") {
		return true
	}
	c := filmZoomOut.ReplaceAllString(filmNegatedMove.ReplaceAllString(strings.ToLower(camera), ""), "")
	return filmPushMove.MatchString(c)
}

// filmShotAsksPushIn also reads the timed segments, whose actions may carry the camera move.
func filmShotAsksPushIn(sh *filmShot) bool {
	if filmAsksPushIn(sh.Camera) {
		return true
	}
	for _, c := range sh.Cuts {
		if filmAsksPushIn(c.Camera) || (strings.Contains(strings.ToLower(c.Action), "camera") && filmAsksPushIn(c.Action)) {
			return true
		}
	}
	return false
}

// filmStillCamera reports whether a shot's camera must be locked: it says so, or it names no move at
// all (a camera line without one used to be left for the video model to fill in with its own moves).
func filmStillCamera(camera string) bool {
	if filmStaticCamera(camera) {
		return true
	}
	if filmThai(camera) || filmMoveMentionThai.MatchString(camera) {
		return false // Thai typed by hand: the move cannot be read here, so nothing is assumed.
	}
	return !filmAnyMove.MatchString(filmNegatedMove.ReplaceAllString(strings.ToLower(camera), ""))
}
