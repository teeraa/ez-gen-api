package facade

import (
	"testing"
	"time"

	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
)

func TestOverviewJobsListsWorkNow(t *testing.T) {
	t.Parallel()
	now := time.Now()
	n := 1
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	out := overviewJobs([]repo.OverviewJob{
		{Menu: "film", Kind: "shot_video", ID: "done", Target: "shot:a", Title: "เรื่อง", EpisodeNumber: &n, Shots: "a:cut,b:angle,c:cut", State: "succeeded", CreatedAt: ago(9), UpdatedAt: ago(4)},
		{Menu: "film", Kind: "shot_video", ID: "old try", Target: "shot:c", Shots: "a:cut,b:angle,c:cut", State: "failed", CreatedAt: ago(20), UpdatedAt: ago(15)},
		{Menu: "film", Kind: "shot_video", ID: "again", Target: "shot:c", Title: "เรื่อง", Shots: "a:cut,b:angle,c:cut", State: "active", Progress: 140, CreatedAt: ago(2), UpdatedAt: now},
		{Menu: "film", Kind: "element_image", ID: "img", Target: "element:x", Title: "เรื่อง", Element: "เมย์", State: "failed", CreatedAt: ago(3), UpdatedAt: ago(1)},
		{Menu: "film", Kind: "plan", ID: "stuck", Target: "plan:p", Title: "เรื่อง", State: "active", CreatedAt: ago(40), UpdatedAt: now},
		{Menu: "video", Kind: "video", ID: "q", Target: "q", State: "queued", CreatedAt: ago(1), UpdatedAt: ago(1)},
	}, now)
	got := []string{}
	for _, i := range out.Items {
		got = append(got, i.ID)
	}
	want := []string{"q", "again", "stuck", "img", "done"}
	if len(got) != len(want) || out.Active != 3 {
		t.Fatalf("items %v active %d", got, out.Active)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
	q, again, stuck, img, done := out.Items[0], out.Items[1], out.Items[2], out.Items[3], out.Items[4]
	if q.Status != "queued" || q.Title != "สร้างวิดีโอ" || again.Detail != "สร้างวิดีโอ ฉาก 2 · ช็อต 1" || again.Progress != 99 || again.Slow || again.FinishedAt != nil {
		t.Errorf("running: %+v %+v", q, again)
	}
	if !stuck.Slow || img.Reason != "การสร้างภาพองค์ประกอบไม่สำเร็จ" || img.Detail != "สร้างภาพองค์ประกอบ เมย์" {
		t.Errorf("slow and failed: %+v %+v", stuck, img)
	}
	if done.Title != "เรื่อง · ตอน 1" || done.Detail != "สร้างวิดีโอ ฉาก 1 · ช็อต 1" || done.FinishedAt == nil {
		t.Errorf("done: %+v", done)
	}
}
