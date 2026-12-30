package tests

import (
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

func TestMapProviderStatus(t *testing.T) {
	t.Parallel()
	cases := []struct {
		provider modelark.ProviderStatus
		expected models.JobStatus
	}{
		{modelark.ProviderStatusQueued, models.JobStatusSubmitted},
		{modelark.ProviderStatusRunning, models.JobStatusProcessing},
		{modelark.ProviderStatusSucceeded, models.JobStatusSucceeded},
		{modelark.ProviderStatusFailed, models.JobStatusFailed},
		{modelark.ProviderStatusCancelled, models.JobStatusCancelled},
		{modelark.ProviderStatusExpired, models.JobStatusFailed},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(string(tc.provider), func(t *testing.T) {
			t.Parallel()
			got := modelark.MapProviderStatus(tc.provider)
			if got != tc.expected {
				t.Errorf("MapProviderStatus(%q) = %q, want %q", tc.provider, got, tc.expected)
			}
		})
	}
}

func TestQualityToResolution(t *testing.T) {
	t.Parallel()
	if modelark.QualityToResolution("high") != "1080p" {
		t.Error("high quality should map to 1080p")
	}
	if modelark.QualityToResolution("standard") != "720p" {
		t.Error("standard quality should map to 720p")
	}
	if modelark.QualityToResolution("") != "720p" {
		t.Error("empty quality should default to 720p")
	}
}

func TestMockClient_CreateAndGet(t *testing.T) {
	t.Parallel()
	mock := modelark.NewMockClient()
	mock.NextTaskID = "cgt-test-abc"

	ctx := t.Context()
	id, err := mock.CreateTask(ctx, modelark.CreateTaskRequest{
		Model:   "dreamina-seedance-2-0-fast-260128",
		Content: []modelark.ContentItem{{Type: modelark.ContentTypeText, Text: "hello"}},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if id != "cgt-test-abc" {
		t.Errorf("unexpected task id: %q", id)
	}

	// Manually set a result for polling
	mock.SetTask("cgt-test-abc", &modelark.TaskResult{
		ProviderTaskID: "cgt-test-abc",
		Status:         modelark.ProviderStatusSucceeded,
		VideoURL:       "https://provider.example.com/video.mp4",
	})

	result, err := mock.GetTask(ctx, "cgt-test-abc")
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if result.Status != modelark.ProviderStatusSucceeded {
		t.Errorf("expected succeeded, got %q", result.Status)
	}
	if result.VideoURL == "" {
		t.Error("expected non-empty video URL")
	}
}

func TestMockClient_GetUnknownTask(t *testing.T) {
	t.Parallel()
	mock := modelark.NewMockClient()
	_, err := mock.GetTask(t.Context(), "cgt-unknown")
	if err == nil {
		t.Error("expected error for unknown task, got nil")
	}
}

func TestJobStatus_IsTerminal(t *testing.T) {
	t.Parallel()
	terminal := []models.JobStatus{
		models.JobStatusSucceeded,
		models.JobStatusFailed,
		models.JobStatusCancelled,
	}
	nonTerminal := []models.JobStatus{
		models.JobStatusQueued,
		models.JobStatusSubmitted,
		models.JobStatusProcessing,
	}
	for _, s := range terminal {
		if !s.IsTerminal() {
			t.Errorf("expected %q to be terminal", s)
		}
	}
	for _, s := range nonTerminal {
		if s.IsTerminal() {
			t.Errorf("expected %q to be non-terminal", s)
		}
	}
}

func mustRegistry(t *testing.T, override string) *modelark.Registry {
	t.Helper()
	r, err := modelark.NewRegistry(override)
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	return r
}

func TestModelConfig_SupportsOutput(t *testing.T) {
	t.Parallel()
	registry := mustRegistry(t, "")
	cases := []struct {
		name     string
		model    string
		ratio    string
		duration int
		want     bool
	}{
		{"classic within range", "violet-classic", "16:9", 10, true},
		{"classic max duration", "violet-classic", "21:9", 12, true},
		{"classic too long", "violet-classic", "16:9", 15, false},
		{"classic unknown ratio", "violet-classic", "2:1", 5, false},
		{"realism long duration", "violet-realism", "16:9", 30, true},
		{"motion over max", "violet-motion-2", "16:9", 20, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, ok := registry.Lookup(tc.model)
			if !ok {
				t.Fatalf("model %q not registered", tc.model)
			}
			if got := cfg.SupportsOutput(tc.ratio, tc.duration); got != tc.want {
				t.Errorf("SupportsOutput(%q, %d) = %v, want %v", tc.ratio, tc.duration, got, tc.want)
			}
		})
	}
}

func TestRegistry_ClassicCapabilities(t *testing.T) {
	t.Parallel()
	cfg, _ := mustRegistry(t, "").Lookup("violet-classic")
	if cfg.ProviderModelID != "seedance-1-0-pro-250528" || cfg.SupportsAudio || cfg.SupportsRefImage || !cfg.SupportsImgVideo {
		t.Errorf("unexpected violet-classic config: %+v", cfg)
	}
}

func TestRegistry_OverrideRoutesAllModels(t *testing.T) {
	t.Parallel()
	registry := mustRegistry(t, "seedance-1-0-pro-250528")
	for id, provider := range registry.Routes() {
		if provider != "seedance-1-0-pro-250528" {
			t.Errorf("%s routes to %q", id, provider)
		}
	}
	cfg, _ := registry.Lookup("violet-realism")
	if cfg.SupportsAudio || cfg.MaxDuration != 12 || cfg.DisplayName != "Violet Realism" {
		t.Errorf("override must use the provider's capabilities and keep the display name: %+v", cfg)
	}
}

func TestRegistry_DefaultMapping(t *testing.T) {
	t.Parallel()
	cfg, _ := mustRegistry(t, "").Lookup("violet-realism")
	if cfg.ProviderModelID != "dreamina-seedance-2-5-260628" || !cfg.SupportsAudio {
		t.Errorf("unexpected default mapping: %+v", cfg)
	}
}

func TestRegistry_RejectsUnknownProviderModel(t *testing.T) {
	t.Parallel()
	if _, err := modelark.NewRegistry("seedance-9-9"); err == nil {
		t.Error("expected error for unknown provider model")
	}
	if _, ok := mustRegistry(t, "").Lookup("nonexistent-model"); ok {
		t.Error("unknown internal model must not resolve")
	}
}
