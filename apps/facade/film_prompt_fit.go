package facade

// Fitting a shot's video prompt under the prompt limit: long free texts are shortened step by step
// (filmBrief.Squeeze) instead of refusing the shot.

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// filmPromptRoom keeps space in a shortened prompt for the timing line the worker adds once the
// dubbed lines exist (filmDubTiming / SpeechEnd).
const filmPromptRoom = 800

func filmPromptRunes(j *filmVideoJob) int {
	return max(utf8.RuneCountInString(j.ReferencePrompt), utf8.RuneCountInString(j.ContinuePrompt))
}

// filmPromptsFit: every prompt of the job is at most the limit minus room.
func filmPromptsFit(j *filmVideoJob, room int) bool {
	for _, p := range []string{j.ReferencePrompt, j.ContinuePrompt, j.PlainReferencePrompt, j.PlainContinuePrompt} {
		if p != "" && utf8.RuneCountInString(p) > filmPromptRuneLimit-room {
			return false
		}
	}
	return true
}

// filmBuildPrompts writes the job's prompts from brief the way the video request first built them:
// the plain prompts without the audio reference, then, for voice-first jobs, the ones with it.
func filmBuildPrompts(j *filmVideoJob, brief filmBrief, continued bool) {
	plain := brief
	plain.AudioRef, plain.Native = false, false
	j.ReferencePrompt, j.ContinuePrompt = filmReferencePrompt(&plain), ""
	if continued {
		j.ContinuePrompt = filmContinuePrompt(&plain)
	}
	if !j.VoiceFirst {
		return
	}
	j.PlainReferencePrompt, j.PlainContinuePrompt = j.ReferencePrompt, j.ContinuePrompt
	j.ReferencePrompt = filmReferencePrompt(&brief)
	if continued {
		j.ContinuePrompt = filmContinuePrompt(&brief)
	}
}

// filmPromptTexts are the shot's own texts that go into its prompt, with the names the studio uses.
func filmPromptTexts(sh *filmShot) [][2]string {
	out := [][2]string{{"สิ่งที่เกิดขึ้นในช็อต", sh.Action}, {"มุมกล้อง", sh.Camera}, {"ตำแหน่งตัวละคร (blocking)", sh.Blocking}, {"เสียงประกอบ", sh.Audio}}
	var cuts strings.Builder
	for _, c := range sh.Cuts {
		cuts.WriteString(c.Camera + c.Action)
	}
	out = append(out, [2]string{"ช็อตย่อยในคลิป", cuts.String()})
	var lines strings.Builder
	for _, l := range sh.Dialogue {
		lines.WriteString(l.Line + l.Delivery)
	}
	return append(out, [2]string{"บทพูดและน้ำเสียง", lines.String()})
}

// filmPromptLongest names the longest of the shot's texts, for the refusal message.
func filmPromptLongest(sh *filmShot) string {
	parts := filmPromptTexts(sh)
	sort.SliceStable(parts, func(a, b int) bool { return utf8.RuneCountInString(parts[a][1]) > utf8.RuneCountInString(parts[b][1]) })
	return fmt.Sprintf("“%s” (%d ตัวอักษร)", parts[0][0], utf8.RuneCountInString(parts[0][1]))
}

// filmPromptParts lists every text's length, for the log.
func filmPromptParts(sh *filmShot, b *filmBrief) string {
	var w strings.Builder
	for _, p := range filmPromptTexts(sh) {
		fmt.Fprintf(&w, "%s=%d ", p[0], utf8.RuneCountInString(p[1]))
	}
	if b.Scene != nil {
		fmt.Fprintf(&w, "scene=%d ", utf8.RuneCountInString(b.Scene.Time+b.Scene.Identity))
	}
	fmt.Fprintf(&w, "after=%d positions=%d cast=%d", utf8.RuneCountInString(b.After), utf8.RuneCountInString(b.Positions), len(b.Cast))
	return w.String()
}

// filmPositionLabel is "ฉาก N · ช็อต M " of shot i, for messages.
func filmPositionLabel(d *filmDocument, i int) string {
	for n, sc := range filmScenes(d.Shots) {
		for k, j := range sc {
			if j == i {
				return filmPosLabel(n+1, k+1) + " "
			}
		}
	}
	return "ช็อต"
}
