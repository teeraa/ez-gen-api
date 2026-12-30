package repositories

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// VideoTaskRepository finds the work waiting for a provider video task, whichever menu made it.
type VideoTaskRepository struct{ db *gorm.DB }

func NewVideoTaskRepository(db *gorm.DB) *VideoTaskRepository { return &VideoTaskRepository{db} }

// Wake makes the owner of a provider task ask the provider for its status now instead of at the
// next scheduled check. It never changes a job's result. Film and Director jobs are only woken
// when the task has finished: while it runs they estimate progress on their own.
func (r *VideoTaskRepository) Wake(c context.Context, taskID string, finished bool) (int64, error) {
	q := r.db.WithContext(c).Model(&models.VideoGenerationJob{}).
		Where("provider_task_id=? AND status IN ? AND deleted_at IS NULL AND last_polled_at IS NOT NULL", taskID, []models.JobStatus{models.JobStatusSubmitted, models.JobStatusProcessing}).
		Update("last_polled_at", nil)
	if q.Error != nil {
		return 0, wrapErr("wake video job", q.Error)
	}
	woken := q.RowsAffected
	if !finished {
		return woken, nil
	}
	for _, table := range []string{"film_jobs", "director_jobs"} {
		n, e := r.wakeWaiting(c, table, taskID)
		if e != nil {
			return woken, wrapErr("wake "+table, e)
		}
		woken += n
	}
	return woken, nil
}

// wakeWaiting ends the wait of the jobs whose stored task handle is taskID. A job a worker holds
// right now is "submitting" and is left alone.
func (r *VideoTaskRepository) wakeWaiting(c context.Context, table, taskID string) (int64, error) {
	name, e := json.Marshal(taskID)
	if e != nil {
		return 0, e
	}
	var woken int64
	e = r.db.WithContext(c).Transaction(func(tx *gorm.DB) error {
		var rows []struct {
			ID     uuid.UUID
			Output []byte
		}
		// output is bytea holding compact JSON; matching bytes avoids casting every waiting row.
		if e := tx.Raw("SELECT id, output FROM "+table+" WHERE status='waiting' AND position(convert_to(?, 'UTF8') in output) > 0 FOR UPDATE", `"taskId":`+string(name)).Scan(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			var task map[string]json.RawMessage
			if e := json.Unmarshal(row.Output, &task); e != nil {
				return e
			}
			// Without checkedAt the worker asks the provider on its next turn.
			delete(task, "checkedAt")
			output, e := json.Marshal(task)
			if e != nil {
				return e
			}
			if e := tx.Table(table).Where("id=?", row.ID).Updates(map[string]any{"output": output, "lease_until": time.Now().Add(-time.Second)}).Error; e != nil {
				return e
			}
			woken++
		}
		return nil
	})
	return woken, e
}
