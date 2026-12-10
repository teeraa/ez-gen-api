package facade

import (
	"context"
	"errors"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

func TestAIChatRefundable(t *testing.T) {
	provider := errors.New("provider unavailable")
	for _, tc := range []struct {
		name    string
		failure error
		final   string
		meta    aiChatMeta
		job     string
		want    bool
	}{
		{"success", nil, "done", aiChatMeta{Steps: 1}, "", false},
		{"provider down before any reply", provider, "", aiChatMeta{}, "", true},
		{"provider failed mid-way", provider, "", aiChatMeta{Steps: 3}, "", true},
		{"server timeout", context.DeadlineExceeded, "", aiChatMeta{Steps: 3}, "", true},
		{"client left before any reply", context.Canceled, "", aiChatMeta{}, "", true},
		{"client left after the model answered", context.Canceled, "", aiChatMeta{Steps: 4}, "", false},
		{"client left after a tool sub-call", context.Canceled, "", aiChatMeta{Steps: 1}, "", false},
		{"failure but proposal ready", provider, "", aiChatMeta{Steps: 2, Proposal: &dto.VideoEditorAIChatProposalDTO{}}, "", false},
		{"failure but story job started", provider, "", aiChatMeta{Steps: 2}, "job", false},
	} {
		if got := aiChatRefundable(tc.failure, tc.final, tc.meta, tc.job); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestStoryAnalysisBilled(t *testing.T) {
	if !storyAnalysisBilled(&modelark.StoryAnalysisError{Code: "ANALYSIS_INVALID_OUTPUT"}) {
		t.Fatal("unusable model output must keep the charge")
	}
	for _, code := range []string{"ANALYSIS_UNAVAILABLE", "ANALYSIS_REJECTED", "ANALYSIS_NOT_CONFIGURED", "ANALYSIS_UNCERTAIN"} {
		if storyAnalysisBilled(&modelark.StoryAnalysisError{Code: code}) {
			t.Fatalf("%s must be refunded", code)
		}
	}
	if storyAnalysisBilled(errors.New("network")) {
		t.Fatal("plain provider error must be refunded")
	}
}
