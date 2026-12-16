package facade

import (
	"regexp"
	"strings"
)

// filmChatRule lets the assistant answer a question about the story instead of asking back what
// to make or edit. The answer goes out as "question", which ends the job free (planAsk).
const filmChatRule = `Intent first: decide what the user's latest message asks for before anything else. Make or change something (an outline, scenes, shots, elements) ONLY when the message asks for it. A question, a greeting, a remark or a check ("จำเรื่องตอนก่อนได้ไหม", "ตอนที่แล้วจบยังไง", "ลิโป้คือใคร") is answered, never drafted: return "intent": "answer", never start a draft or an edit the user did not ask for, and never offer one as already done.
Questions and conversation: when the user asks a question or talks about the story instead of asking for a change (what happened in earlier episodes, who a character is, what a scene or shot shows, how long the episode is, advice on where to take the story), answer it directly: put the answer in "question" (Thai, up to 6 sentences, concrete: names, events, which episode) and leave every other field empty (no scenes, no ops). Answer only from the context given here (series context with previousEpisodes, story, scenes, shots, elements); when the context does not hold the answer, say so plainly and never invent past events. You may end with one short offer of a next step. Never answer a question with a question back. A request phrased as a question ("เพิ่มฉากได้ไหม", "ช่วยทำให้ตื่นเต้นขึ้นได้ไหม") is a request: do it.
`

// filmChatAnswer is the answer to give when the assistant answered instead of making or changing
// something ("" otherwise); whatever else it returned is dropped, so nothing is drafted unasked.
func filmChatAnswer(intent, question, reply string) string {
	if !strings.EqualFold(strings.TrimSpace(intent), "answer") {
		return ""
	}
	if q := strings.TrimSpace(question); q != "" {
		return q
	}
	return strings.TrimSpace(reply)
}

// filmQuestionWords marks a Thai or English question.
var filmQuestionWords = regexp.MustCompile(`(?i)[?？]|ไหม|มั้ย|มั๊ย|หรือเปล่า|รึเปล่า|หรือยัง|ยังไง|อย่างไร|ทำไม|อะไร|ใคร|เท่าไร|เท่าไหร่|กี่|ที่ไหน|ตรงไหน|เมื่อไร|เมื่อไหร่|แบบไหน|อันไหน|ตอนไหน|^\s*(?:what|who|why|how|when|where|which|do|does|did|is|are|can|could)\b`)

// filmChatQuestion tells whether a message without a position is a question for the assistant.
func filmChatQuestion(prompt string) bool {
	return filmQuestionWords.MatchString(strings.TrimSpace(prompt))
}
