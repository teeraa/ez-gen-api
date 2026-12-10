package facade

// Dialogue budget. Film clips use native speech: the video model speaks every line itself, with
// the bound voice only as a timbre sample. Too many words for a shot's seconds make it rush, slur
// or drop Thai words, so every shot holds at most (seconds - 1) x filmLineCharsPerSecond spoken
// characters (the first second is the speaker settling before the line). The planner is told the
// budget and must split long dialogue across more shots; plans are checked and repaired against it;
// and a video is refused up front for a shot over budget instead of rendering garbled speech.
// The web editor counts the same way (film-workspace.tsx, dialogueChars).

import (
	"fmt"
	"strings"
	"unicode"
)

const filmLineCharsPerSecond = 8

// filmDialogueRule is the planner rule for every style.
const filmDialogueRule = `
- Dialogue fits its shot: the video model speaks every line itself and rushes, slurs or drops words when a shot holds too many, so all lines of one shot together hold at most (seconds - 1) x 8 Thai characters, spaces and punctuation not counted (5 s: 32, 6 s: 40, 8 s: 56, 10 s: 72, 15 s: 112). Count before answering. When a moment needs more words, never cram them and never cut what the user asked to be said: split the exchange across more shots (one line or one speaker's turn per shot, cutting between speaker and listener) or lengthen the shot up to 15 s. Leave out "..." pauses in short shots; "delivery" never asks for slow speech or long pauses in a shot under 8 seconds.`

// filmDialogueChars counts the spoken characters of lines: letters, marks and digits only.
func filmDialogueChars(lines []string) int {
	n := 0
	for _, l := range lines {
		for _, r := range l {
			if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) {
				n++
			}
		}
	}
	return n
}

// filmDialogueBudget is how many spoken characters a shot of seconds can hold.
func filmDialogueBudget(seconds int) int {
	return max(1, seconds-1) * filmLineCharsPerSecond
}

func filmPlanLineTexts(lines []filmPlanLine) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.Line
	}
	return out
}

func filmLineTexts(lines []filmLine) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.Line
	}
	return out
}

// filmPlanDialogueIssues lists the planned shots that break the dialogue rules, as feedback the
// planner can act on. Kept shots ("keep") are not the planner's to fix here.
func filmPlanDialogueIssues(shots []filmPlanShot) []string {
	out := []string{}
	for i, sh := range shots {
		if sh.Keep > 0 || len(sh.Dialogue) == 0 {
			continue
		}
		seconds := min(max(sh.Seconds, filmMinSeconds), filmMaxSeconds)
		if n, budget := filmDialogueChars(filmPlanLineTexts(sh.Dialogue)), filmDialogueBudget(seconds); n > budget {
			out = append(out, fmt.Sprintf("shot %d (scene %d) has %d characters of dialogue in %d s, but at most %d fit", i+1, sh.Scene, n, seconds, budget))
		}
	}
	return out
}

// filmDialogueRepair is the prompt suffix asking the planner to fix dialogue issues in its answer.
func filmDialogueRepair(issues []string) string {
	return "\nYour previous answer breaks the dialogue rule: " + strings.Join(issues, "; ") + ". Answer again with the complete corrected JSON: split those lines across more shots (cutting between speaker and listener) or lengthen the shot up to 15 s, keep every line's meaning and keep the total length."
}

// filmDialogueWarnings names the stored shots still over the dialogue budget, for the reply.
func filmDialogueWarnings(shots []filmShot) string {
	over := []string{}
	for n, idx := range filmScenes(shots) {
		for m, i := range idx {
			sh := &shots[i]
			if len(sh.Dialogue) == 0 {
				continue
			}
			if c, budget := filmDialogueChars(filmLineTexts(sh.Dialogue)), filmDialogueBudget(sh.Seconds); c > budget {
				over = append(over, fmt.Sprintf("%s (%d/%d ตัวอักษร)", filmPosLabel(n+1, m+1), c, budget))
			}
		}
	}
	if len(over) == 0 {
		return ""
	}
	return " · บทพูดยาวเกินช็อต: " + strings.Join(over, ", ") + " ย่อบทหรือแบ่งช็อตก่อนสร้างวิดีโอ"
}

// filmDialogueCheck refuses a video for a shot whose dialogue would come out garbled.
func filmDialogueCheck(sh *filmShot) error {
	if len(sh.Dialogue) == 0 {
		return nil
	}
	if c, budget := filmDialogueChars(filmLineTexts(sh.Dialogue)), filmDialogueBudget(sh.Seconds); c > budget {
		return &DirectorError{Status: 400, Code: "DIALOGUE_TOO_LONG", Message: fmt.Sprintf("บทพูดในช็อตนี้ยาว %d ตัวอักษร แต่ช็อต %d วินาทีพูดได้ราว %d ตัวอักษร ถ้ายาวกว่านี้ตัวละครจะพูดเร็วจนเพี้ยน กรุณาย่อบท แบ่งเป็นหลายช็อต หรือเพิ่มความยาวช็อต", c, sh.Seconds, budget)}
	}
	return nil
}
