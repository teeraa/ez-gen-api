package tests

import (
	"context"
	"testing"

	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/google/uuid"
)

// Workers hold and check a running job every few seconds. Only what a page shows is a change;
// otherwise the events make every page load again at that rate.
func TestUserEventVersionsIgnoreWorkerHousekeeping(t *testing.T) {
	db := filmQueueDB(t)
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS director_point_accounts(user_id uuid PRIMARY KEY, balance bigint)`,
		`CREATE TABLE studio_pipelines(id uuid PRIMARY KEY, user_id uuid, status text, stage text, character_job_id uuid, character_asset_id uuid, video_job_id uuid, video_asset_id uuid, lease_until timestamptz, updated_at timestamptz DEFAULT now(), deleted_at timestamptz)`,
		`CREATE TABLE video_generation_jobs(id uuid PRIMARY KEY, user_id uuid, status text, progress int DEFAULT 0, current_step text, output_media_key text, last_polled_at timestamptz, updated_at timestamptz DEFAULT now(), deleted_at timestamptz)`,
	} {
		if e := db.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	user, store := filmQueueUser(t, db), repo.NewUserEventRepository(db)
	run := func(q string, args ...any) {
		t.Helper()
		if e := db.Exec(q, args...).Error; e != nil {
			t.Fatal(e)
		}
	}
	run(`INSERT INTO studio_pipelines(id,user_id,status,stage) VALUES (?,?,'processing','video')`, uuid.New(), user)
	run(`INSERT INTO video_generation_jobs(id,user_id,status) VALUES (?,?,'processing')`, uuid.New(), user)
	read := func() string {
		t.Helper()
		v, e := store.Versions(context.Background(), []uuid.UUID{user})
		if e != nil {
			t.Fatal(e)
		}
		return v[user.String()]["video"]
	}
	last := read()
	if last == "" {
		t.Fatal("no version")
	}
	run(`UPDATE studio_pipelines SET lease_until=now(), updated_at=now()+interval '1 minute'`)
	run(`UPDATE video_generation_jobs SET last_polled_at=now(), updated_at=now()+interval '1 minute'`)
	if got := read(); got != last {
		t.Fatalf("housekeeping told as a change: %s, was %s", got, last)
	}
	for _, q := range []string{
		`UPDATE video_generation_jobs SET progress=40`,
		`UPDATE video_generation_jobs SET status='succeeded'`,
		`UPDATE studio_pipelines SET stage='save_video'`,
		`UPDATE studio_pipelines SET deleted_at=now()`,
	} {
		run(q)
		got := read()
		if got == last {
			t.Fatalf("not told: %s", q)
		}
		last = got
	}
}
