package facade

// Held objects. Video models let a held prop float free, drift between hands or bend while the
// hand holding it does something else (an umbrella hovering while its holder knocks on a door,
// its canopy folding). Every clip whose text has someone holding something gets a grip rule.

import "regexp"

// filmHoldPattern finds a shot whose text has a character holding or carrying something.
var filmHoldPattern = regexp.MustCompile(`(?i)\b(?:hold|holds|holding|held|carr(?:y|ies|ying|ied)|grip(?:s|ping|ped)?|clutch(?:es|ing|ed)?|wield(?:s|ing)?|umbrella|parasol)\b|ถือ|กางร่ม|ร่ม|หิ้ว`)

// filmHeldObjects keeps held objects in their hands and in shape for the whole clip.
const filmHeldObjects = "[Held objects] Whatever a character holds stays firmly in the same hand for the whole clip with the grip visible: it never floats, drifts away from the hand, detaches or swaps hands unless the action shows the hand-over; a hand that holds something does no other task, and the other hand does the rest. Rigid parts keep their shape and size: an open umbrella keeps a round, taut canopy with straight ribs on a straight shaft, never bending, folding, wobbling or changing color."

// filmHoldsObject reports whether a shot's text has someone holding or carrying something.
func filmHoldsObject(sh *filmShot) bool {
	text := sh.Action + " " + sh.Blocking
	for _, c := range sh.Cuts {
		text += " " + c.Action
	}
	return filmHoldPattern.MatchString(text)
}
