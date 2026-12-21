package facade

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/characterdesign"
)

// A film character is a person, an animal or a creature. Only people get the realistic portrait
// plus faceless costume reference (the video provider rejects real human faces); animals and
// creatures are drawn as themselves and their own image is the video reference. Prompts built for
// people ("one real person", "costume reference") turn an animal into a person in a mascot suit,
// so every character prompt branches on filmSubjectOf.

const (
	filmSubjectHuman    = "human"
	filmSubjectAnimal   = "animal"
	filmSubjectCreature = "creature"
)

var filmSubjects = map[string]bool{"": true, filmSubjectHuman: true, filmSubjectAnimal: true, filmSubjectCreature: true}

// filmSubjectOf is the effective subject of an element: "" for locations and props, the stored
// subject of a character, or (stored "") the subject detected from its spec.
func filmSubjectOf(el *models.FilmElement) string {
	if el == nil || el.Kind != "character" {
		return ""
	}
	if el.Subject != "" {
		return el.Subject
	}
	return filmDetectSubject(el.Spec)
}

// filmHumanCharacter is true for a person character, the only kind that needs a faceless reference.
func filmHumanCharacter(el *models.FilmElement) bool {
	return filmSubjectOf(el) == filmSubjectHuman
}

// filmSubjectScan is how much of a spec is read: the subject noun opens a spec.
const filmSubjectScan = 200

// filmThaiHumanLead: a clear Thai person word this close to the start makes the character a person
// even after an animal word, because Thai nicknames are often animals ("นกเป็นผู้หญิงอายุ 25").
// Only filmThPersonLead words count there: short words such as "คน", "สาว" or "เด็ก" also describe
// animals ("แมวสาว", "แมวที่คนในบ้านรัก"), so they only win when they come first.
const filmThaiHumanLead = 40

var (
	filmEnHuman    = regexp.MustCompile(`\b(man|men|woman|women|boy|boys|girl|girls|person|people|child|children|kid|kids|teen|teenager|lady|ladies|gentleman|guy|human|warrior|soldier|monk|king|queen|prince|princess|grandmother|grandfather|mother|father)\b`)
	filmEnCreature = regexp.MustCompile(`\b(dragons?|unicorns?|phoenix|griffins?|gryphons?|monsters?|robots?|aliens?|demons?|yetis?|kaiju|creatures?|naga|qilin|kirin|pegasus|pegasi|wyverns?|hydras?|basilisks?|chimeras?|krakens?|cerberus|hippogriffs?|winged horses?|flying horses?|garuda)\b`)
	filmEnAnimal   = regexp.MustCompile(`\b(animals?|cats?|kittens?|kitty|dogs?|puppy|puppies|pups?|hounds?|retrievers?|poodles?|shiba|corgis?|huskies|husky|birds?|parrots?|owls?|eagles?|hawks?|crows?|ravens?|chickens?|hens?|roosters?|chicks?|ducks?|ducklings?|geese|goose|penguins?|horses?|ponies|pony|foals?|cows?|calf|calves|oxen|ox|bulls?|buffalo(es)?|pigs?|piglets?|sheep|lambs?|goats?|rabbits?|bunny|bunnies|hamsters?|mice|mouse|rats?|squirrels?|foxes|fox|wolves|wolf|bears?|pandas?|tigers?|lions?|lioness|leopards?|cheetahs?|elephants?|monkeys?|apes?|gorillas?|chimpanzees?|deer|giraffes?|zebras?|camels?|frogs?|toads?|turtles?|tortoises?|snakes?|lizards?|geckos?|crocodiles?|alligators?|fish|fishes|sharks?|whales?|dolphins?|octopus|crabs?|butterfl(y|ies)|bees?|otters?|raccoons?|hedgehogs?|koalas?|kangaroos?|sloths?|capybaras?|seals?|walrus)\b`)

	filmThHuman = []string{"ผู้ชาย", "ผู้หญิง", "ชายหนุ่ม", "หญิงสาว", "ชาย", "หญิง", "เด็ก", "หนุ่ม", "สาว", "คน", "มนุษย์", "นักรบ", "ทหาร", "ลุง", "ป้า", "คุณยาย", "คุณตา"}
	// filmThPersonLead are unambiguous person words for the lead rule; "เป็น" + a short person word
	// ("นกเป็นคนขี้อาย", "นกเป็นสาวออฟฟิศ") counts as well.
	filmThPersonLead = []string{"ผู้ชาย", "ผู้หญิง", "ชายหนุ่ม", "หญิงสาว", "มนุษย์", "นักรบ", "ทหาร", "คุณยาย", "คุณตา", "เป็นคน", "เป็นสาว", "เป็นหนุ่ม", "เป็นเด็ก", "เป็นชาย", "เป็นหญิง", "เป็นลุง", "เป็นป้า"}
	filmThCreature   = []string{"มังกร", "ยูนิคอร์น", "หุ่นยนต์", "สัตว์ประหลาด", "ปีศาจ", "เอเลี่ยน", "พญานาค", "กิเลน", "อสุรกาย", "เพกาซัส", "เพกาซุส", "ยูนิคอน", "ม้ามีปีก", "ม้าบิน", "ไฮดรา", "ครุฑ", "คชสีห์", "ราชสีห์", "เหรา", "กริฟฟิน", "ฟีนิกซ์", "หงส์เพลิง"}
	filmThAnimal     = []string{"สัตว์", "แมว", "สุนัข", "หมา", "นก", "ม้า", "วัว", "ควาย", "หมู", "แพะ", "กระต่าย", "แฮมสเตอร์", "กระรอก", "จิ้งจอก", "หมี", "แพนด้า", "เสือ", "สิงโต", "ช้าง", "ลิง", "กวาง", "ยีราฟ", "อูฐ", "กบ", "เต่า", "งู", "จิ้งจก", "ตุ๊กแก", "จระเข้", "ปลา", "ฉลาม", "วาฬ", "โลมา", "ผีเสื้อ", "ผึ้ง", "นาก", "เม่น", "ไก่", "เป็ด", "ห่าน", "เพนกวิน", "นกฮูก", "หนูแฮมสเตอร์"}
	// Thai words that contain a subject word but mean something else; blanked before matching.
	filmThFalseWords = []string{"ชายหาด", "ชายคา", "ชายฝั่ง", "ชายป่า", "ชายเสื้อ", "หมาย", "หมู่", "ปลาย", "ม้านั่ง", "ม้าหมุน", "ลิงก์", "นกหวีด", "แพะรับบาป", "งูๆปลาๆ", "หมูกระทะ", "ไก่ทอด", "สัตว์เลี้ยงของ"}
)

// filmDetectSubject guesses whether a spec describes a person, an animal or a creature: the
// earliest subject word wins, a Thai human word near the start wins, and no match means a person.
func filmDetectSubject(spec string) string {
	if subject, ok := filmFindSubject(spec); ok {
		return subject
	}
	return filmSubjectHuman
}

// filmFindSubject is filmDetectSubject that also says whether any subject word was found, so a
// caller can try several texts (a library asset's prompt, description and name) in turn.
func filmFindSubject(spec string) (string, bool) {
	runes := []rune(strings.ToLower(strings.TrimSpace(spec)))
	if len(runes) > filmSubjectScan {
		runes = runes[:filmSubjectScan]
	}
	text := string(runes)
	for _, w := range filmThFalseWords {
		text = strings.ReplaceAll(text, w, strings.Repeat("_", len(w)))
	}
	lead := string([]rune(text)[:min(len([]rune(text)), filmThaiHumanLead)])
	for _, w := range filmThPersonLead {
		if strings.Contains(lead, w) {
			return filmSubjectHuman, true
		}
	}
	best, subject := len(text)+1, ""
	consider := func(at int, s string) {
		if at >= 0 && at < best {
			best, subject = at, s
		}
	}
	for _, c := range []struct {
		re *regexp.Regexp
		s  string
	}{{filmEnHuman, filmSubjectHuman}, {filmEnCreature, filmSubjectCreature}, {filmEnAnimal, filmSubjectAnimal}} {
		if loc := c.re.FindStringIndex(text); loc != nil {
			consider(loc[0], c.s)
		}
	}
	for _, c := range []struct {
		words []string
		s     string
	}{{filmThHuman, filmSubjectHuman}, {filmThCreature, filmSubjectCreature}, {filmThAnimal, filmSubjectAnimal}} {
		for _, w := range c.words {
			consider(strings.Index(text, w), c.s)
		}
	}
	// A creature is often described through its base animal ("ม้าเพกาซัส", "a horse with wings
	// like a pegasus"), so a creature word anywhere in the opening beats an earlier animal word.
	if subject == filmSubjectAnimal {
		if filmEnCreature.MatchString(text) {
			return filmSubjectCreature, true
		}
		for _, w := range filmThCreature {
			if strings.Contains(text, w) {
				return filmSubjectCreature, true
			}
		}
	}
	return subject, subject != ""
}

// filmSubjectNoun names the subject inside prompts.
func filmSubjectNoun(subject string) string {
	if subject == filmSubjectCreature {
		return "creature"
	}
	return "animal"
}

// subject is the job's character subject; jobs queued before subjects detect it from the spec.
func (in filmElementJob) subject() string {
	if in.Kind != "character" {
		return ""
	}
	if in.Subject != "" {
		return in.Subject
	}
	return filmDetectSubject(in.Spec)
}

// An upright clothed animal tempts image models to keep the four-legged body and add a human
// pair of legs (six limbs), so animal and creature prompts state the limb count outright.
const (
	filmAnatomyLimbs = "Correct anatomy: one body, one head, and exactly as many legs as its species really has: a cat, dog or other four-legged animal has exactly four legs in total, a bird two legs and two wings. No extra legs, arms, paws, heads or tails."
	filmUprightLimbs = "If it stands upright, it is a single upright body balanced on its two hind legs, and its two front legs are its arms, four limbs in total; there is no horizontal four-legged body or extra pair of legs behind it, and shorts, trousers, socks or shoes go only on those two hind legs."
)

// filmNonHumanCharacterPrompt is the reference image prompt of an animal or creature character.
// It says what the subject is not, because "character" plus a photoreal style otherwise yields a
// person in a costume or mascot suit.
func filmNonHumanCharacterPrompt(in filmElementJob, style, spec string) string {
	if in.subject() == filmSubjectCreature {
		return filmCreatureCharacterPrompt(in, style, spec)
	}
	noun := filmSubjectNoun(in.subject())
	not := "It is a real " + noun + ", not a person: no human body, no human face or skin, not a person wearing a costume, mascot suit, onesie, mask or fur suit, no human hands or feet."
	limbs := filmAnatomyLimbs
	if in.Filmed {
		return fmt.Sprintf("Art style: %s.\nFull-body reference photo of %s, a real living %s: %s.\n%s True-to-life %s anatomy, proportions and natural stance as described, every part of the body visible, real fur, feathers, scales or skin texture. %s Plain light-gray backdrop, soft natural window light from one side, no clothing or accessories unless described. No text, logos or watermarks.", style, in.Name, noun, spec, not, noun, limbs)
	}
	return fmt.Sprintf("Art style: %s.\nFull-body character reference of %s, a %s character: %s.\nOne %s only, its whole body visible, with its own %s anatomy and proportions as described; standing upright, clothing or human-like gestures only if the description says so. %s %s %s Plain light-gray studio background, soft even lighting. No text, logos or watermarks.", style, in.Name, noun, spec, noun, noun, limbs, filmUprightLimbs, not)
}

// filmCreatureCharacterPrompt is the reference image prompt of a fantasy creature: never "a real
// living creature", which turns a dragon into a snake or a komodo dragon.
func filmCreatureCharacterPrompt(in filmElementJob, style, spec string) string {
	not := "It is not an ordinary person or a person in a costume, mascot suit or fur suit; it has a human-like body or face only when this creature does by nature."
	if in.Filmed {
		return fmt.Sprintf("Art style: %s.\nFull-body photorealistic reference of %s, a fantasy creature rendered like a believable live-action feature-film creature: %s.\n%s %s %s Believable weight, realistic scales, feathers, fur, hide or skin texture, every part of the body visible. Plain light-gray backdrop, soft natural window light from one side, no clothing or accessories unless described. No text, logos or watermarks.", style, in.Name, spec, characterdesign.CreatureIdentity, characterdesign.CreatureAnatomy, not)
	}
	return fmt.Sprintf("Art style: %s.\nFull-body character reference of %s, a fantasy creature character: %s.\nOne creature only, its whole body visible, with its own anatomy and proportions as described. %s %s %s Plain light-gray studio background, soft even lighting. No text, logos or watermarks.", style, in.Name, spec, characterdesign.CreatureIdentity, characterdesign.CreatureAnatomy, not)
}

// filmNonHumanCastLine tells the video model an animal or creature performs as itself.
func filmNonHumanCastLine(el *models.FilmElement) string {
	if filmSubjectOf(el) == filmSubjectCreature {
		return fmt.Sprintf("%s is a fantasy creature performing as itself with believable movement for its own anatomy, keeping exactly the features of its reference in every frame and adding none; never an ordinary real animal such as a snake, lizard or komodo dragon, never a human actor, a person in a costume or mascot suit, or a human face.", filmCharacterName(el))
	}
	noun := filmSubjectNoun(filmSubjectOf(el))
	return fmt.Sprintf("%s is a real %s performing as itself with natural %s anatomy and movement and only its real number of legs (four for a cat or dog), never extra legs or a second body; never a human actor, a person in a costume or mascot suit, or a human face.", filmCharacterName(el), noun, noun)
}
