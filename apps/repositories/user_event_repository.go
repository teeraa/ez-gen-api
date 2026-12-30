package repositories

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// userEventTables are the tables behind each topic an open page can follow. All have user_id and
// updated_at.
var userEventTables = []struct {
	topic  string
	tables []string
}{
	{"film", []string{"film_jobs", "film_episodes", "film_series_exports"}},
	{"video", []string{"video_generation_jobs", "studio_pipelines"}},
	{"director", []string{"director_jobs", "director_projects"}},
	{"story", []string{"story_flow_projects"}},
	{"editor", []string{"video_editor_exports", "video_editor_assets", "video_editor_ai_jobs", "storyboard_exports"}},
	{"marketplace", []string{"marketplace_contents", "tiktok_posts"}},
}

var userEventQuery, userEventArgs = func() (string, int) {
	var parts []string
	for _, group := range userEventTables {
		for _, table := range group.tables {
			parts = append(parts, `SELECT user_id::text AS "user", '`+group.topic+`' AS topic, '`+table+`' AS part, max(updated_at)::text AS version FROM `+table+` WHERE user_id IN ? GROUP BY user_id`)
		}
	}
	parts = append(parts, `SELECT user_id::text, 'points', 'balance', balance::text FROM director_point_accounts WHERE user_id IN ?`)
	return strings.Join(parts, " UNION ALL ") + ` ORDER BY 1, 2, 3`, len(parts)
}()

// UserEventRepository tells what changed for the users who have a page open.
type UserEventRepository struct{ db *gorm.DB }

func NewUserEventRepository(db *gorm.DB) *UserEventRepository { return &UserEventRepository{db} }

// Versions returns, per user and topic, a text that differs once something in the topic changed.
// It is one query however many users are asked about.
func (r *UserEventRepository) Versions(ctx context.Context, users []uuid.UUID) (map[string]map[string]string, error) {
	out := make(map[string]map[string]string, len(users))
	if len(users) == 0 {
		return out, nil
	}
	args := make([]any, userEventArgs)
	for i := range args {
		args[i] = users
	}
	var rows []struct{ User, Topic, Part, Version string }
	if e := r.db.WithContext(ctx).Raw(userEventQuery, args...).Scan(&rows).Error; e != nil {
		return nil, wrapErr("user event versions", e)
	}
	for _, user := range users {
		out[user.String()] = map[string]string{}
	}
	for _, row := range rows {
		if topics := out[row.User]; topics != nil {
			topics[row.Topic] += row.Part + "=" + row.Version + ";"
		}
	}
	return out, nil
}

// OnWrite calls fn after every statement of this process that changed a row. fn must return at
// once. A change inside a longer transaction is reported before it is visible to others.
func OnWrite(db *gorm.DB, fn func()) error {
	wrote := func(tx *gorm.DB) {
		if tx.Error == nil && tx.RowsAffected > 0 && !tx.DryRun {
			fn()
		}
	}
	if e := db.Callback().Create().After("gorm:commit_or_rollback_transaction").Register("events:create", wrote); e != nil {
		return e
	}
	if e := db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register("events:update", wrote); e != nil {
		return e
	}
	if e := db.Callback().Delete().After("gorm:commit_or_rollback_transaction").Register("events:delete", wrote); e != nil {
		return e
	}
	return db.Callback().Raw().After("gorm:raw").Register("events:raw", wrote)
}
