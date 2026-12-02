package facade

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
)

type overviewTestSigner struct{}

func (overviewTestSigner) SignedURL(_ context.Context, k string, _ time.Duration) (string, time.Time, error) {
	return "signed/" + k, time.Now(), nil
}

func TestOverviewFilmVideosListsExportThenFinishedClips(t *testing.T) {
	n, title := 2, ""
	eps := []repo.OverviewFilmEpisode{{ProjectID: "p", SeriesID: "s", SeriesName: "เรื่อง", EpisodeNumber: &n, EpisodeTitle: &title, Document: []byte(`{"shots":[
		{"id":"a","seconds":5,"transition":"cut","video":{"status":"succeeded","clipKey":"k1"}},
		{"id":"b","seconds":4,"transition":"angle","video":{"status":"failed"}},
		{"id":"c","seconds":6,"transition":"cut","video":{"status":"succeeded","clipKey":"k3"}}],
		"export":{"status":"succeeded","key":"x","clipCount":2}}`)}}
	items, keys := overviewFilmVideos(eps, "")
	if len(items) != 3 || keys[0] != "x" || items[0].Kind != "film_video" || items[0].Title != "เรื่อง · ตอน 2" {
		t.Fatalf("items %+v keys %v", items, keys)
	}
	if items[2].Subtitle != "ฉาก 2 · ช็อต 1 · 6 วิ" || items[2].Href != "/studio/film/s/p" {
		t.Fatalf("clip %+v", items[2])
	}
	(&OverviewFacade{storage: overviewTestSigner{}}).sign(context.Background(), items, keys)
	if items[1].URL == nil || *items[1].URL != "signed/k1" {
		t.Fatalf("signed %v", items[1].URL)
	}
	if got, _ := overviewFilmVideos(eps, "ไม่มี"); len(got) != 0 {
		t.Fatalf("search kept %d items", len(got))
	}
}

func TestOverviewMenuBuckets(t *testing.T) {
	m := overviewMenu("video", []repo.OverviewStatusCount{{Status: "succeeded", N: 3}, {Status: "needs_attention", N: 1}, {Status: "queued", N: 2}})
	if m.Total != 6 || m.Succeeded != 3 || m.Failed != 1 || m.Active != 2 {
		t.Fatalf("%+v", m)
	}
	p := overviewProducts([]repo.OverviewStatusCount{{Status: "active", N: 2}, {Status: "draft", N: 1}, {Status: "archived", N: 4}})
	if p.Succeeded != 2 || p.Active != 1 || p.Failed != 4 || p.Total != 7 {
		t.Fatalf("%+v", p)
	}
}

func TestBuildPointUsageZeroFillsAndTotals(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	buckets := []time.Time{day(19), day(20), day(21)}
	rows := []repo.PointUsageRow{
		{Bucket: day(19), Menu: "video", Amount: 120},
		{Bucket: day(19), Menu: "image", Amount: 30},
		{Bucket: day(21), Menu: "video", Amount: 40},
		{Bucket: day(21), Menu: "film", Amount: -5},   // net refund: dropped
		{Bucket: day(10), Menu: "video", Amount: 999}, // outside range: ignored
	}
	out := buildPointUsage("day", buckets, rows)
	if out.Range != "day" || len(out.Buckets) != 3 {
		t.Fatalf("%+v", out)
	}
	if out.Buckets[0].Video != 120 || out.Buckets[0].Image != 30 || out.Buckets[0].Label != "19 พ.ย." {
		t.Fatalf("bucket0 %+v", out.Buckets[0])
	}
	if out.Buckets[1].Video != 0 || out.Buckets[2].Video != 40 {
		t.Fatalf("fill %+v", out.Buckets)
	}
	if out.Total != 190 {
		t.Fatalf("total %d", out.Total)
	}
	if out.ByMenu[0].Key != "video" || out.ByMenu[0].Points != 160 {
		t.Fatalf("byMenu order %+v", out.ByMenu)
	}
	if len(out.ByMenu) != 4 {
		t.Fatalf("byMenu must list every menu: %+v", out.ByMenu)
	}
}

func TestOverviewPointLabels(t *testing.T) {
	d := time.Date(2026, 1, 9, 0, 0, 0, 0, time.UTC)
	if got := overviewPointLabel("day", d); got != "9 ม.ค." {
		t.Fatalf("day label %q", got)
	}
	if got := overviewPointLabel("month", d); got != "ม.ค. 69" {
		t.Fatalf("month label %q", got)
	}
	if got := overviewPointLabel("year", d); got != "2569" {
		t.Fatalf("year label %q", got)
	}
}

func TestOverviewReasonCollapsesAndClamps(t *testing.T) {
	if got := overviewReason("  line one\n\n line  two \t"); got != "line one line two" {
		t.Fatalf("collapse %q", got)
	}
	long := strings.Repeat("ก", 200)
	got := overviewReason(long)
	if n := utf8.RuneCountInString(got); n != 160 || got[len(got)-len("…"):] != "…" {
		t.Fatalf("clamp len=%d %q", n, got)
	}
}

func TestOverviewFailedReasonAlwaysHasText(t *testing.T) {
	cases := []struct {
		name, menu, kind, status, message, code, want string
	}{
		{"stored message wins", "image", "", "failed", "  เครือข่าย\nล่ม ", "GENERATION_FAILED", "เครือข่าย ล่ม"},
		{"known code", "video", "", "failed", "", "PROVIDER_TIMEOUT", "ผู้ให้บริการตอบกลับช้าเกินกำหนด"},
		{"unknown code falls to status", "image", "", "cancelled", "", "WEIRD_CODE", "ยกเลิกงานนี้แล้ว"},
		{"video needs attention", "video", "", "needs_attention", "", "", "ค้างระหว่างดำเนินการ ต้องตรวจสอบ"},
		{"film step from kind", "film", "shot_video", "failed", "", "", "การสร้างวิดีโอช็อตไม่สำเร็จ"},
		{"film cancelled", "film", "export", "cancelled", "", "", "ยกเลิกการรวมไฟล์ภาพยนตร์"},
	}
	for _, c := range cases {
		if got := overviewFailedReason(c.menu, c.kind, c.status, c.message, c.code); got != c.want {
			t.Fatalf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}
