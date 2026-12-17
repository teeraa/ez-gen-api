package facade

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeSubjectModel struct {
	answer string
	err    error
	calls  int
	prompt string
}

func (m *fakeSubjectModel) Analyze(_ context.Context, _, prompt string) (string, error) {
	m.calls++
	m.prompt = prompt
	return m.answer, m.err
}

func TestSubjectClassifierUsesModelAndCaches(t *testing.T) {
	m := &fakeSubjectModel{answer: "```json\n{\"subject\":\"creature\"}\n```"}
	s := NewSubjectClassifier(m, "gemini-test")
	// "เสือ" alone would be an animal by keywords; the model knows a winged tiger is a creature.
	for i := 0; i < 2; i++ {
		if got := s.resolveAutoSubject(context.Background(), "เสือมีปีกสีทอง"); got != filmSubjectCreature {
			t.Fatalf("got %q, want creature", got)
		}
	}
	if m.calls != 1 {
		t.Errorf("model called %d times, want 1 (cached)", m.calls)
	}
	if !strings.Contains(m.prompt, "เสือมีปีกสีทอง") {
		t.Errorf("prompt lacks the description: %s", m.prompt)
	}
}

func TestSubjectClassifierFallsBackToKeywords(t *testing.T) {
	for _, m := range []*fakeSubjectModel{{err: errors.New("down")}, {answer: `{"subject":"robot"}`}, {answer: "not json"}} {
		s := NewSubjectClassifier(m, "gemini-test")
		if got := s.resolveAutoSubject(context.Background(), "แมวดำ"); got != filmSubjectAnimal {
			t.Errorf("answer %q err %v: got %q, want animal", m.answer, m.err, got)
		}
	}
	var none *SubjectClassifier
	if got := none.resolveAutoSubject(context.Background(), "ม้าเพกาซัส"); got != filmSubjectCreature {
		t.Errorf("nil classifier: got %q, want creature", got)
	}
	if NewSubjectClassifier(&fakeSubjectModel{}, "") != nil {
		t.Error("no model must give a nil classifier")
	}
}
