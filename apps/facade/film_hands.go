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

// filmHandPattern finds a shot whose text puts hands to work: its hands are looked at.
var filmHandPattern = regexp.MustCompile(`(?i)\b(hands?|fists?|fingers?|fingertips?|palms?|thumbs?|wrists?|knuckles|glove[sd]?|grabs?|clench(?:es|ed|ing)?|clasps?|squeez(?:es|ed|ing))\b|มือ|กำปั้น|นิ้ว`)

// filmHandIntegrity keeps a hand attached to its arm. In close inserts the model drew only a row of
// fingers coming out from behind a cardigan, with no back of the hand, wrist or forearm.
const filmHandIntegrity = "[Hands and arms] Every visible hand is a whole hand attached to its owner's arm: fingers and thumb join the back of the hand or the palm, then the wrist, then the forearm in its own sleeve, running without a gap to the elbow and body or out of the edge of the frame on the side where that arm belongs. Never a floating fist, never fingers alone, never a hand growing out of clothing or cut off behind it. Five fingers with natural length and joints; a closed fist shows the back of the hand and the thumb folded over the fingers. In a close insert the wrist and part of the sleeved forearm stay in frame.\n"

// filmShowsHands reports whether a shot's text puts hands to work or in close view.
func filmShowsHands(sh *filmShot) bool {
	text := sh.Action + " " + sh.Camera
	for _, c := range sh.Cuts {
		text += " " + c.Action + " " + c.Camera
	}
	return filmHandPattern.MatchString(text)
}
