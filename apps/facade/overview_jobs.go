package facade

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
)

// The navbar's work list. It is about now, not a history: finished work leaves by itself, and a job
// that never ends does not sit there spinning for ever.
const (
	overviewJobsLimit = 30
	// overviewJobDone / overviewJobFailed are how long finished work stays in the list.
	overviewJobDone   = 10 * time.Minute
	overviewJobFailed = 30 * time.Minute
	// overviewJobGone: work running longer than any worker allows (2 h for a video) is dropped.
	overviewJobGone = 3 * time.Hour
)

// overviewJobUsual is how long each kind of work takes at the most on an ordinary day; past it the
// list says that it is slow.
var overviewJobUsual = map[string]time.Duration{
	"element_image": 10 * time.Minute, "image": 10 * time.Minute, "shot_redub": 10 * time.Minute,
	"plan": 15 * time.Minute, "shot_video": 25 * time.Minute, "video": 30 * time.Minute,
	"export": 30 * time.Minute, "editor_export": 30 * time.Minute, "series_export": time.Hour,
}

var overviewJobLabel = map[string]string{
	"element_image": "สร้างภาพองค์ประกอบ", "image": "สร้างภาพ", "shot_redub": "พากย์เสียงใหม่",
	"plan": "AI เขียนบทและวางช็อต", "shot_video": "สร้างวิดีโอ", "video": "สร้างวิดีโอ",
	"export": "รวมไฟล์ภาพยนตร์", "editor_export": "ส่งออกวิดีโอ", "series_export": "รวมทุกตอนเป็นวิดีโอเดียว",
}

// Jobs lists what the user's work is doing right now across the creation menus.
func (f *OverviewFacade) Jobs(c context.Context, user string) (dto.OverviewJobsDTO, error) {
	uid, e := uuid.Parse(user)
	if e != nil {
		return dto.OverviewJobsDTO{}, ErrValidation
	}
	now := time.Now()
	rows, e := f.repo.RecentJobs(c, uid, now.Add(-overviewJobGone), now.Add(-overviewJobDone), now.Add(-overviewJobFailed), overviewJobsLimit)
	if e != nil {
		return dto.OverviewJobsDTO{}, e
	}
	return overviewJobs(rows, now), nil
}

func overviewJobs(rows []repo.OverviewJob, now time.Time) dto.OverviewJobsDTO {
	out := dto.OverviewJobsDTO{Items: []dto.OverviewJobDTO{}, Now: now.UTC()}
	// Newest first: an older try of the same thing says nothing any more.
	sort.SliceStable(rows, func(a, b int) bool { return rows[a].CreatedAt.After(rows[b].CreatedAt) })
	seen := map[string]bool{}
	for _, r := range rows {
		key := r.Menu + r.Kind + r.Target
		if seen[key] {
			continue
		}
		seen[key] = true
		title := overviewTitle(r.Title)
		if title == "" {
			title = overviewJobLabel[r.Kind]
		}
		if r.EpisodeNumber != nil {
			title += fmt.Sprintf(" · ตอน %d", *r.EpisodeNumber)
		}
		item := dto.OverviewJobDTO{ID: r.ID, Menu: r.Menu, Kind: r.Kind, Title: title, Detail: overviewJobDetail(r), Href: r.Href, StartedAt: r.CreatedAt.UTC()}
		switch r.State {
		case "succeeded", "failed":
			item.Status = r.State
			at := r.UpdatedAt.UTC()
			item.FinishedAt = &at
			if r.State == "failed" {
				item.Reason = overviewFailedReason(r.Menu, r.Kind, "failed", r.Message, r.Code)
			}
		default:
			item.Status = "running"
			if r.State == "queued" {
				item.Status = "queued"
			}
			item.Progress = max(0, min(99, r.Progress))
			usual := overviewJobUsual[r.Kind]
			item.Slow = usual > 0 && now.Sub(r.CreatedAt) > usual
			out.Active++
		}
		out.Items = append(out.Items, item)
	}
	// Running work first, then what just ended, latest first.
	rank := func(i dto.OverviewJobDTO) (int, time.Time) {
		if i.FinishedAt == nil {
			return 0, i.StartedAt
		}
		return 1, *i.FinishedAt
	}
	sort.SliceStable(out.Items, func(a, b int) bool {
		ra, ta := rank(out.Items[a])
		rb, tb := rank(out.Items[b])
		if ra != rb {
			return ra < rb
		}
		return ta.After(tb)
	})
	return out
}

// overviewJobDetail says what is made: "สร้างวิดีโอ ฉาก 2 · ช็อต 1", "สร้างภาพองค์ประกอบ @เมย์".
func overviewJobDetail(r repo.OverviewJob) string {
	label := overviewJobLabel[r.Kind]
	if label == "" {
		label = "งานเบื้องหลัง"
	}
	if r.Element != "" {
		return label + " " + r.Element
	}
	if _, id, ok := strings.Cut(r.Target, ":"); ok && r.Shots != "" {
		// Scenes are runs of shots; a cut starts the next scene (same rule as the studio).
		scene, shot := 0, 0
		for i, s := range strings.Split(r.Shots, ",") {
			sid, transition, _ := strings.Cut(s, ":")
			if i == 0 || transition == "cut" {
				scene, shot = scene+1, 0
			}
			shot++
			if sid == id {
				return fmt.Sprintf("%s ฉาก %d · ช็อต %d", label, scene, shot)
			}
		}
	}
	return label
}
