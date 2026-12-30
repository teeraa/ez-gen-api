package tests

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/google/uuid"
)

func TestVideoTaskWakeMakesOnlyTheTasksOwnerDue(t *testing.T) {
	db := filmQueueDB(t)
	c, now := context.Background(), time.Now()
	if e := db.Exec(`CREATE TABLE video_generation_jobs(id uuid PRIMARY KEY, provider_task_id text, status text, last_polled_at timestamptz, updated_at timestamptz, deleted_at timestamptz)`).Error; e != nil {
		t.Fatal(e)
	}
	video := func(task, status string) uuid.UUID {
		id := uuid.New()
		if e := db.Exec(`INSERT INTO video_generation_jobs(id,provider_task_id,status,last_polled_at) VALUES (?,?,?,?)`, id, task, status, now).Error; e != nil {
			t.Fatal(e)
		}
		return id
	}
	mine, other, done := video("cgt-1", "processing"), video("cgt-10", "processing"), video("cgt-1", "succeeded")

	later := now.Add(time.Hour)
	user := filmQueueUser(t, db)
	film := func(status, task string) models.FilmJob {
		j := filmQueueJob(t, db, user, status, now, &later)
		if e := db.Table("film_jobs").Where("id=?", j.ID).Update("output", []byte(`{"taskId":"`+task+`","submittedAt":"2026-12-30T04:00:00Z","checkedAt":"2026-12-30T04:01:00Z","mode":"edit"}`)).Error; e != nil {
			t.Fatal(e)
		}
		return j
	}
	waiting, prefix, held := film("waiting", "cgt-1"), film("waiting", "cgt-10"), film("submitting", "cgt-1")

	due := func(id uuid.UUID) bool {
		var n int64
		db.Raw("SELECT count(*) FROM video_generation_jobs WHERE id=? AND last_polled_at IS NULL", id).Scan(&n)
		return n == 1
	}
	store := repo.NewVideoTaskRepository(db)
	if n, e := store.Wake(c, "cgt-1", false); e != nil || n != 1 || !due(mine) || due(other) || due(done) {
		t.Fatalf("running callback: n=%d err=%v", n, e)
	}
	films := repo.NewFilmRepository(db)
	if j, e := films.Claim(c); e == nil {
		t.Fatalf("a running callback leaves film jobs waiting, claimed %s", j.ID)
	}
	if n, e := store.Wake(c, "cgt-1", true); e != nil || n != 1 {
		t.Fatalf("finished callback: n=%d err=%v", n, e)
	}
	j, e := films.Claim(c)
	if e != nil || j.ID != waiting.ID {
		t.Fatalf("claimed %v err=%v, want %s", j.ID, e, waiting.ID)
	}
	var task map[string]any
	if e = json.Unmarshal(j.Output, &task); e != nil || task["taskId"] != "cgt-1" || task["mode"] != "edit" || task["submittedAt"] == nil || task["checkedAt"] != nil {
		t.Fatalf("task handle after wake: %v %v", task, e)
	}
	if j, e = films.Claim(c); e == nil {
		t.Fatalf("claimed %s; %s waits for another task and %s is held by a worker", j.ID, prefix.ID, held.ID)
	}

	// Director keeps its handle the same way.
	project, director := uuid.New(), uuid.New()
	if e = db.Exec(`INSERT INTO director_projects(id,user_id,name,document) VALUES (?,?,'p','{}')`, project, user).Error; e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(`INSERT INTO director_jobs(id,user_id,project_id,kind,status,snapshot,output,cost,lease_until) VALUES (?,?,?,'video','waiting','{}',?,20,?)`, director, user, project, []byte(`{"taskId":"cgt-2","submittedAt":"2026-12-30T04:00:00Z"}`), later).Error; e != nil {
		t.Fatal(e)
	}
	if n, e := store.Wake(c, "cgt-2", true); e != nil || n != 1 {
		t.Fatalf("director: n=%d err=%v", n, e)
	}
	var ready int64
	if db.Raw("SELECT count(*) FROM director_jobs WHERE id=? AND lease_until < now()", director).Scan(&ready); ready != 1 {
		t.Fatal("director job is still waiting")
	}
}
