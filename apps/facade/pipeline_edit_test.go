package facade

import (
	"context"
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/google/uuid"
)

func (m *pipelineMemory) StartEdit(_ context.Context, id, user string, edit []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.p == nil || m.p.ID.String() != id || m.p.UserID.String() != user {
		return repo.ErrNotFound
	}
	if m.p.Status != "succeeded" {
		return repo.ErrConflict
	}
	m.p.Status, m.p.Stage, m.p.Edit, m.p.FailureCode, m.p.FailureMessage = "queued", "edit", edit, nil, nil
	return nil
}

func (m *pipelineMemory) ReplaceAsset(_ context.Context, assetID, user string, jobID uuid.UUID, key, mediaType string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.as[assetID]
	if a == nil || a.UserID.String() != user || a.AssetType != "video" {
		return repo.ErrNotFound
	}
	if a.JobID != nil && *a.JobID == jobID {
		return nil
	}
	a.JobID, a.StorageKey, a.MediaType = &jobID, &key, &mediaType
	a.Version++
	return nil
}

func TestPipelineEditPromptKeepsTheRestAndTheAnimal(t *testing.T) {
	t.Parallel()
	p := pipelineEditPrompt("  เปลี่ยนเสื้อเป็นสีแดง \"สด\" ", filmSubjectAnimal)
	for _, want := range []string{"Edit the video Video 1", `"เปลี่ยนเสื้อเป็นสีแดง \"สด\""`, "Apply only this change", "same dialogue, voice and sound", "Image 1 is the appearance reference", "real animal", "same length"} {
		if !strings.Contains(p, want) {
			t.Fatalf("edit prompt lacks %q:\n%s", want, p)
		}
	}
	if strings.Contains(pipelineEditPrompt("ใส่หมวก", filmSubjectHuman), "real animal") {
		t.Fatal("a person gets no animal line")
	}
}

// A Seedance 2.5 edit is sent as an explicit edit task with ratio adaptive and duration -1.
func TestPipelineEditPromptNamesEditIntent(t *testing.T) {
	t.Parallel()
	p := pipelineEditPrompt("ใส่หมวก", "")
	if !strings.Contains(p, "Edit the video") || !strings.Contains(p, "modify") {
		t.Fatalf("Seedance 2.5 needs an edit keyword in the prompt:\n%s", p)
	}
}

func finishedPipeline(t *testing.T) (*PipelineFacade, *pipelineMemory, *pipelineVideo, string, string) {
	t.Helper()
	f, m, _, video, user, in := pipelineFixture(t)
	out, e := f.Create(context.Background(), user, in)
	if e != nil {
		t.Fatal(e)
	}
	runPipelineTicks(t, f, 6)
	if m.p.Status != "succeeded" || m.p.VideoAssetID == nil || m.p.VideoJobID == nil {
		t.Fatalf("fixture pipeline not finished: %s/%s", m.p.Status, m.p.Stage)
	}
	return f, m, video, user, out.ID
}

// An edit sends the finished clip as reference video 1 and replaces the Library video in place.
func TestPipelineEditReplacesVideoInPlace(t *testing.T) {
	f, m, video, user, id := finishedPipeline(t)
	c := context.Background()
	before, e := f.Get(c, id, user)
	if e != nil || !before.CanEdit || before.EditPoints <= 0 || before.Edit != nil {
		t.Fatalf("before edit %+v %v", before, e)
	}
	assetID := m.p.VideoAssetID.String()
	oldJob := *m.p.VideoJobID
	oldKey := *m.as[assetID].StorageKey
	sourceKey := *m.js[oldJob.String()].OutputMediaKey
	calls := video.calls

	in := req.EditPipelineRequest{Instruction: "เปลี่ยนเสื้อเป็นสีแดง", IdempotencyKey: uuid.NewString()}
	queued, e := f.Edit(c, id, user, in)
	if e != nil || queued.Stage != "edit" || queued.CanEdit || queued.Edit == nil || queued.Edit.Status != "queued" {
		t.Fatalf("queued edit %+v %v", queued, e)
	}
	if _, e = f.Edit(c, id, user, in); e != nil {
		t.Fatalf("replay of the same edit: %v", e)
	}
	other := in
	other.Instruction = "อย่างอื่น"
	if _, e = f.Edit(c, id, user, other); e == nil {
		t.Fatal("the same key with another instruction must be rejected")
	}
	runPipelineTicks(t, f, 4)
	if video.calls != calls+1 || video.seen.editVideoKey != sourceKey || video.seen.editInstruction != in.Instruction || *video.seen.ReferenceAssetID != m.p.CharacterAssetID.String() {
		t.Fatalf("edit job input key=%q instruction=%q calls=%d", video.seen.editVideoKey, video.seen.editInstruction, video.calls-calls)
	}
	a := m.as[assetID]
	if m.p.Status != "succeeded" || m.p.Stage != "done" || *m.p.VideoJobID == oldJob || *a.StorageKey == oldKey || *a.JobID != *m.p.VideoJobID || a.Version != 2 {
		t.Fatalf("video not replaced: status=%s stage=%s key=%s", m.p.Status, m.p.Stage, *a.StorageKey)
	}
	st := pipelineEditRead(m.p)
	if len(st.History) != 1 || st.History[0].PrevKey != oldKey || st.History[0].PrevJobID != oldJob.String() {
		t.Fatalf("history %+v", st.History)
	}
	after, _ := f.Get(c, id, user)
	if after.Edit == nil || after.Edit.Status != "succeeded" || after.Edit.Count != 1 || !after.CanEdit {
		t.Fatalf("after edit %+v", after.Edit)
	}
}

// A failed edit keeps the video and the pipeline succeeded; only the edit reports the failure.
func TestPipelineFailedEditKeepsVideo(t *testing.T) {
	f, m, _, user, id := finishedPipeline(t)
	c := context.Background()
	assetID := m.p.VideoAssetID.String()
	oldJob, oldKey := *m.p.VideoJobID, *m.as[assetID].StorageKey
	if _, e := f.Edit(c, id, user, req.EditPipelineRequest{Instruction: "ใส่หมวก", IdempotencyKey: uuid.NewString()}); e != nil {
		t.Fatal(e)
	}
	runPipelineTicks(t, f, 1)
	st := pipelineEditRead(m.p)
	if st.JobID == "" {
		t.Fatal("edit job not submitted")
	}
	code := "PROVIDER_OUTPUT_REJECTED"
	m.js[st.JobID].Status, m.js[st.JobID].FailureCode = models.JobStatusFailed, &code
	runPipelineTicks(t, f, 2)
	if m.p.Status != "succeeded" || m.p.Stage != "done" || *m.p.VideoJobID != oldJob || *m.as[assetID].StorageKey != oldKey {
		t.Fatalf("failed edit touched the video: %s/%s", m.p.Status, m.p.Stage)
	}
	if st = pipelineEditRead(m.p); st.Status != "failed" || st.Message == "" || len(st.History) != 0 {
		t.Fatalf("edit state %+v", st)
	}
}

func TestPipelineEditUnavailable(t *testing.T) {
	f, m, _, user, id := finishedPipeline(t)
	var frozen pipelineSnapshot
	frozen.VideoModel, _ = modelark.ProviderModel("seedance-1-0-pro-250528")
	if f.editUnavailable(m.p, frozen) == "" {
		t.Fatal("Seedance 1.0 cannot edit videos")
	}
	if _, e := f.Edit(context.Background(), id, user, req.EditPipelineRequest{Instruction: "   ", IdempotencyKey: uuid.NewString()}); e == nil {
		t.Fatal("an empty instruction must be rejected")
	}
	m.p.Status = "processing"
	if _, e := f.Edit(context.Background(), id, user, req.EditPipelineRequest{Instruction: "ใส่หมวก", IdempotencyKey: uuid.NewString()}); e == nil {
		t.Fatal("a running pipeline cannot be edited")
	}
}
