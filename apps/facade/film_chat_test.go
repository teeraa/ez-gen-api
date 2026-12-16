package facade

import "testing"

func TestFilmChatQuestion(t *testing.T) {
	for p, want := range map[string]bool{
		"จำเรื่องราวของตอนก่อนหน้าได้ไหม": true,
		"ลิโป้คือใคร":         true,
		"Who is the villain?": true,
		"เพิ่มความตื่นเต้น":   false,
		"ให้กล้องซูมเข้า":     false,
	} {
		if got := filmChatQuestion(p); got != want {
			t.Errorf("%q: %v", p, got)
		}
	}
	if q := filmPromptCheck("จำตอนก่อนได้ไหม", [][]int{{0}}, nil); q != "" {
		t.Fatalf("a question goes to the assistant: %q", q)
	}
	if filmChatAnswer("answer", "", "จำได้ ตอนแรก...") != "จำได้ ตอนแรก..." || filmChatAnswer("outline", "q", "r") != "" || filmChatAnswer("Answer", "q", "r") != "q" {
		t.Fatal("filmChatAnswer")
	}
}
