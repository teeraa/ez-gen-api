package facade

// Same set across angle cuts. An "angle" shot is its own generated clip, and until now only text
// tied it to the shot before it: the model rebuilt the room for every cut, so people changed place,
// distances changed and the background was another wall. The clip now also gets real frames of the
// scene as reference images: the previous shot's last frame (where everyone is now) and the scene's
// opening shot (what the set looks like, so small errors do not add up from cut to cut).

import (
	"fmt"
	"strings"
	"time"
)

// filmSetFrameWait is how long an angle shot waits for the previous shot's clip. After it the shot
// is made without the frame: unlike a "continue" shot, it does not need one to start.
const filmSetFrameWait = 45 * time.Minute

// filmSamePlace reports whether two shots are not known to be in different locations.
func filmSamePlace(a, b *filmShot) bool {
	return a.LocationID == "" || b.LocationID == "" || a.LocationID == b.LocationID
}

// filmSetShots are the shots whose frames show the set of shot i: the previous shot, then the
// scene's opening shot when it is another one. Empty unless shot i is an angle cut in the same place.
func filmSetShots(d *filmDocument, i int) []*filmShot {
	if i < 1 || i >= len(d.Shots) || d.Shots[i].Transition != "angle" || !filmSamePlace(&d.Shots[i], &d.Shots[i-1]) {
		return nil
	}
	out := []*filmShot{&d.Shots[i-1]}
	open := i - 1
	for open > 0 && d.Shots[open].Transition != "cut" && filmSamePlace(&d.Shots[i], &d.Shots[open-1]) {
		open--
	}
	if open != i-1 {
		out = append(out, &d.Shots[open])
	}
	return out
}

// filmSetFrames are the storage keys of the finished clips' frames, previous shot first.
func filmSetFrames(d *filmDocument, i, room int) []string {
	keys := []string{}
	for n, sh := range filmSetShots(d, i) {
		if len(keys) < room && sh.Video != nil && sh.Video.Status == "succeeded" && sh.Video.FrameKey != "" {
			keys = append(keys, sh.Video.FrameKey)
		} else if n == 0 {
			// Without the previous shot nobody knows where people are now; the opening alone could
			// put them back where they stood at the start of the scene.
			return nil
		}
	}
	return keys
}

// filmSetLine binds the set frames, sent as the last reference images from number first on.
func filmSetLine(first, count int) string {
	images, last := fmt.Sprintf("Image %d", first), fmt.Sprintf("Image %d", first)
	if count > 1 {
		images = fmt.Sprintf("Images %d and %d", first, first+1)
	}
	var w strings.Builder
	fmt.Fprintf(&w, "[Same set] %s not subjects: they are frames of this same scene. %s is the last moment of the previous shot", images+map[bool]string{true: " are", false: " is"}[count > 1], last)
	if count > 1 {
		fmt.Fprintf(&w, "; Image %d is from the scene's opening shot", first+1)
	}
	fmt.Fprintf(&w, ". They show the one real set and where everyone is in it, and this clip is filmed in exactly that set: the same architecture, furniture, objects, vehicles, signs and lamps, each at the same spot, the same size and the same distance from the others, the same light and weather. Everyone starts where %s leaves them: the same place on the ground, the same distance to each other and to the objects around them, the same posture and the same things in the same hands.\n", last)
	w.WriteString("Only the camera has moved. Work out from these frames what stands behind and beside each person when seen from this shot's camera, and show that; never move, swap, add or remove part of the set to suit the new framing. Do not copy the frames' camera angle, shot size or composition, and do not open on them as a first frame. Faces and costumes come from the character images; a person seen in the frames who is not listed as a character of this shot stays out of view.")
	return w.String()
}
