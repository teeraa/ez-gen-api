package facade

import (
	"regexp"
	"strings"
)

// Action films. A wuxia episode came out with no fight in it: the assassins walked in, two of them
// waited out of focus, the hero was suddenly pinned to a wall, a glowing sword threw everybody back
// at once, and the last third of the film was people standing and looking. Every general rule was
// kept (static camera, small restrained tasks, one action per setup); together they made a fight
// impossible. A story with fighting in it now gets rules of its own, which win over those.

// filmFightPattern finds violence or pursuit in a story text, in English or Thai.
var filmFightPattern = regexp.MustCompile(`(?i)\b(fight(s|ing|er|ers)?|duel(s|ing)?|battle(s|field)?|ambush(es|ed)?|raid(s|ers)?|assassins?|attack(s|ed|ing|ers?)?|martial arts?|wuxia|kung[- ]?fu|swordsm[ae]n|gunfight|shoot-?out|brawl|chase[sd]?|action (film|movie|scene))\b|ต่อสู้|สู้กับ|สู้กัน|ปะทะ|ประมือ|ประดาบ|ฟันดาบ|ดวลดาบ|บู๊|แอ็กชัน|แอคชั่น|แอ็คชั่น|แอคชัน|นักฆ่า|มือสังหาร|ลอบสังหาร|จู่โจม|โจมตี|บุกโจมตี|ไล่ล่า|กำลังภายใน|จอมยุทธ|ชกต่อย|ชกมวย|มวยไทย|ชกกัน|ยิงกัน|สงคราม|สู้รบ|ศึกตัดสิน`)

// filmNotFight is the same words used for something else: an illness, a cause, a contest, an advert.
var filmNotFight = regexp.MustCompile(`(?i)\b(heart|panic|asthma|anxiety)[- ]attacks?\b|\b(dance|dancing|rap|singing|cook(ing)?|chef|legal|court|sales|price|snowball|pillow|food)[- ](battles?|fights?|duels?)\b|\bfight(s|ing)? (for|cancer|illness|addiction|poverty|back tears|the urge|sleep)\b|(ต่อสู้|สู้|ปะทะ)(กับ|เพื่อ)?\s*(โรค|มะเร็ง|ชีวิต|ความ|อาการ|ตัวเอง|ใจ|อุปสรรค|โชคชะตา|ปัญหา|คดี|ฝัน)|(แดด|แสง|ฝุ่น|มลภาวะ|เชื้อโรค|แบคทีเรีย|สิว)\S{0,12}โจมตี`)

// filmActionStory reports whether the job's story may have fighting or pursuit in it. It only decides
// whether the action rules are shown; the rules themselves say which scenes they are for, and the
// director marks its fight scenes itself (filmDirectorScene.Fight).
func filmActionStory(in *filmPlanJob) bool {
	texts := []string{in.Prompt, in.Outline}
	for _, m := range in.History {
		texts = append(texts, m.Text)
	}
	for _, s := range in.Scenes {
		texts = append(texts, s.Goal, s.Obstacle, s.State)
	}
	for _, s := range in.Skills {
		texts = append(texts, s.Name, s.Directive)
	}
	for _, sh := range in.Shots {
		texts = append(texts, sh.Action)
	}
	for _, t := range texts {
		if filmFightPattern.MatchString(filmNotFight.ReplaceAllString(t, " ")) {
			return true
		}
	}
	return false
}

const filmActionRules = `- Action scenes: these rules are ONLY for scenes in which people physically fight, attack or chase each other for real; there they win over "static", "small restrained task" and "one physical action" above. Every other scene keeps the general rules, also in the same film: a quarrel in words, an illness, a contest, a dance, sport, play, comedy, a dream of success or a scare is not a fight.
  * Share: in an episode built on a fight, at least half of the seconds are people attacking, defending, falling or running. It opens on the threat already moving fast (a charge, a blade cutting something) within the first 2 seconds, not on people walking up. Everything after the last blow together takes at most a quarter of the episode.
  * Escalation: write the fight as steps that each cost something: the hero is overpowered and loses something (a weapon breaks, he is thrown into a wall), is cornered, turns it with one concrete move, then meets a stronger opponent. Every step is on screen: never open a shot on someone already pinned, disarmed, wounded or beaten when no shot showed how.
  * Full force: every attack is meant to hit and has visible consequences on bodies and on the place: knees buckle, a man slams into planks and they crack, a post is cut through, dust and splinters burst. Use hard verbs (hacks, slams, kicks, hurls, smashes), never "raises the blade toward", "presses", "sweeps away" or "steps back one pace". No gore is needed: weight, damage and reaction show the force.
  * Complete strokes: a cut is a whole sweep that passes THROUGH its target along the line of the edge and travels on beyond it; say from which side of the frame to which. A thrust goes point first; an overhead cut comes down. The blade never stops at the target or touches it sideways.
  * Everybody fights: opponents attack in turn or together and are answered one by one, each beaten in a different, physical way. Nobody waits in the background, and a glow, a shockwave or magic never does the work of the fight: at most one such effect in the episode, after real blows have been traded.
  * Setups: 1.5-2 seconds each, one exchange (attack, answer, result) or its half in each, always with both fighters or the thing that is hit in frame. At most 4 setups in a clip of 6 seconds, 5 in 8-9 seconds. A held blade-lock lasts one setup at most.
  * Camera of a blow: a setup in which a blow lands or people run may be "Handheld tracking medium two-shot, 35mm, side-on, camera jolts on the hit": it moves sideways with the fighters at a constant distance. Never a zoom, push in, orbit or crane, and the setups between the blows stay static.
  * After the fight the damage stays: broken things stay broken, clothes torn, breath short, hands shaking.
`

// filmPlanRulesFor is every rule a planning prompt of this job carries; fight adds the action rules.
func filmPlanRulesFor(in *filmPlanJob, fight bool) string {
	rules := filmPlanRulesText(in.Filmed) + filmStyleRules(in.Style) + "\n"
	if fight {
		rules += filmActionRules
	}
	return rules + filmSkillsText(in.Skills)
}

var (
	// filmBlow is someone striking, hitting or being hit; filmBlowLands its visible result.
	filmBlow      = regexp.MustCompile(`(?i)\b(hack(s|ing)?|slash(es|ing)?|strik(es|ing)|stab(s|bing)?|thrusts?|swings?|lunge[sd]?|punch(es)?|kick(s|ing)?|smash(es)?|slam(s|ming)?|charg(es|ing)|chops? (clean )?(through|down|at)|cuts? (at|high|low|down|clean)|attack(s|ing)?|parr(y|ies)|hurls?|tackles?|clash(es)?|trades?|elbows?|drives? (a|his|her) (boot|fist|knee|blade|sword)|(crash|sweep)(es|s) (down|his|her|him|the))\b`)
	filmBlowLands = regexp.MustCompile(`(?i)\b(block(s|ed)?|catch(es)?|parr(y|ies)|dodg(e|es)|duck(s)?|drops?|meets?|stops? it|hits?|slam(s)?|crash(es)?|falls?|flips?|flies|staggers?|reels?|skid(s|ding)?|snaps?|crack(s|ing)?|splinter(s)?|sparks?|hurls?|throws?|thrown|knock(s|ed)?|buckl(e|es|ing)|through|spins? away|beats? (it|the)|jumps? back|rolls?)\b`)
	// filmIdleSetup is a setup whose first verb is a state: nothing happens in it.
	filmIdleSetup = regexp.MustCompile(`(?i)^\W*(?:(?:the|a|an|only|one|two|three|four|five|last|seen from below)[\s,]+)*(?:[@#]?[\p{L}\p{M}'’-]+[\s,]+){1,4}?(?:still\s+)?(?:stands?|waits?|remains?|stays?|holds?|keeps?|listens?|watch(?:es)?|looks?|stares?)\b`)
	filmRuns      = regexp.MustCompile(`(?i)\b(sprint(s|ing)?|run(s|ning)?|chas(es|ing)|burst(s|ing)?|flee(s|ing)?|scrambl(es|ing)|leap(s|ing)?|dash(es|ing)?)\b`)
)

// filmHitCamera reports whether a setup may use the handheld fight camera: a blow or a run is in it.
func filmHitCamera(action string) bool {
	return filmBlow.MatchString(action) || filmRuns.MatchString(action)
}

// filmStaticIdle reports a setup in which nobody does anything.
func filmStaticIdle(action string) bool {
	a := strings.TrimSpace(action)
	return filmIdleSetup.MatchString(a) && !filmHitCamera(a)
}
