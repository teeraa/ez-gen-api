package facade

import (
	"regexp"
	"strings"
)

// Inside and outside of one place. A location has one reference picture, and it shows one side of
// the wall: a cafe element shows the counter. A clip that also plays on the pavement in front of it
// was still told that everyone is in that picture for the whole clip, so a man walking past in the
// rain ended up at the counter under an open umbrella. Plans now give each side its own location
// element; clips that still cross the wall are told which side the picture shows.

// filmSidesRule is the planner's rule: one location element, and one clip, per side of a wall.
const filmSidesRule = `- Inside and outside are two places: a building used from both sides gets two location elements (for example "ร้านกาแฟ" for the room with its counter, "หน้าร้านกาแฟ" for the pavement, facade, window and door seen from the street), each spec describing only what a camera standing on that side sees. A clip is filmed from one side of the wall only: every setup in its "cuts" has the camera on that side, and its "location" is that side's element. Going through a door is two clips: inside she pushes the door and leaves frame; the next clip, a new scene with the outside element, has her coming out. Someone on the other side may be seen only through the window or the open door, with the glass or door frame between them and the camera; say so in "action" and "blocking" ("outside, beyond the glass"). A person in the rain with an open umbrella is never placed indoors.
`

var (
	// filmRoomSpec finds a location described as a room; filmStreetSpec one described from outside.
	filmRoomSpec   = regexp.MustCompile(`(?i)\b(interior|indoors?|inside|counter|shelves|shelf|room|kitchen|ceiling|sofa|couch|bed|desk|desks|tables?|hallway|lobby)\b`)
	filmStreetSpec = regexp.MustCompile(`(?i)\b(facade|façade|exterior|in front of|outside of|pavement|sidewalk|awning|crossing|courtyard|garden)\b`)
	// filmOutdoors finds people or a camera on the street side ("street light" alone is only light).
	filmOutdoors    = regexp.MustCompile(`(?i)\b(outside|outdoors?|pavement|sidewalk|curb|kerb|doorstep|awning|street|in(?:to)? the rain)\b`)
	filmStreetLight = regexp.MustCompile(`(?i)\bstreet ?(lights?|lamps?)\b`)
	filmFromOutside = regexp.MustCompile(`(?i)\b(from (the )?(\w+ ){0,2}(street|curb|kerb|pavement|sidewalk|road|outside|doorstep)|camera outside)\b`)
)

// filmCrossesWall reports whether a shot set in a room also plays in the street in front of it.
func filmCrossesWall(b *filmBrief) bool {
	if b.Location == nil || !filmRoomSpec.MatchString(b.Location.Spec) || filmStreetSpec.MatchString(b.Location.Spec) {
		return false
	}
	text := b.Shot.Action + " " + b.Shot.Camera + " " + b.Shot.Blocking
	for _, c := range b.Shot.Cuts {
		text += " " + c.Action + " " + c.Camera
	}
	return filmOutdoors.MatchString(filmStreetLight.ReplaceAllString(text, " "))
}

// filmSidesLine tells the model that the location picture shows one side of the wall only.
const filmSidesLine = "[Inside and outside] This place has a room and a street in front of it, with a wall, window and door between them. The location picture shows ONE side only; the other side is built to match it (seen from the street: the building's facade, its lit window and door, wet pavement and the road under open sky). A person written on the pavement, street, curb or doorstep, or walking past, is OUTDOORS for the whole time: open air around them, weather falling on them or their umbrella, the facade or the street behind them; never at the counter, never among the furniture, never under the ceiling of the room. A person written inside stays behind the glass. When the camera is inside, people outdoors are seen only through the window or the open door. Nobody changes side unless the action shows them go through the door.\n"

// filmSidesLabel marks one setup of a sequence whose camera stands in the street.
func filmSidesLabel(b *filmBrief, camera string) string {
	if filmCrossesWall(b) && filmFromOutside.MatchString(camera) {
		return " Camera OUTDOORS in the street: the open street and the building's facade are around the people, not the room."
	}
	return ""
}

// filmSidesSet corrects the frames of the scene, which may show the other side of the wall.
const filmSidesSet = " If those frames were filmed from the other side of the wall than this shot, take from them only the building, light, weather, clothes and where people are; do not put the room behind someone who is outdoors.\n"

// filmStagingLine is filmStaging, with the two sides of the wall when the shot uses both.
func filmStagingLine(b *filmBrief) string {
	if !filmCrossesWall(b) {
		return filmStaging
	}
	return strings.Replace(filmStaging, "The characters are inside the location, not pasted", "The characters are really in this place, each on their own side of the wall, not pasted", 1)
}
