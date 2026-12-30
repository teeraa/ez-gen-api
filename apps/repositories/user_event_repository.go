package repositories

import (
	"context"
	"log"
	"strings"
	"sync"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// userEventTable is a table an open page follows. state is what a page shows of one row, as SQL.
// Workers write a row every few seconds just to hold or check it, so updated_at only serves for
// tables they do not touch in that way.
type userEventTable struct {
	name, state string
	deletes     bool // has deleted_at
}

// A film or director job goes back and forth between these two while the provider works.
const userEventJobState = `CASE WHEN status IN ('submitting','waiting') THEN 'active' ELSE status END`

// userEventTables are the tables behind each topic. All have user_id and updated_at.
var userEventTables = []struct {
	topic  string
	tables []userEventTable
}{
	{"film", []userEventTable{
		{"film_jobs", `id::text || ` + userEventJobState, false},
		{"film_episodes", `project_id::text || updated_at::text`, false},
		{"film_series_exports", `series_id::text || updated_at::text`, false},
	}},
	{"video", []userEventTable{
		{"video_generation_jobs", `concat_ws('|', id, status, progress, current_step, output_media_key)`, true},
		{"studio_pipelines", `concat_ws('|', id, status, stage, character_job_id, character_asset_id, video_job_id, video_asset_id)`, true},
	}},
	{"director", []userEventTable{
		{"director_jobs", `id::text || ` + userEventJobState, true},
		{"director_projects", `id::text || updated_at::text`, true},
	}},
	{"story", []userEventTable{{"story_flow_projects", `id::text || status || document::text`, true}}},
	{"editor", []userEventTable{
		{"video_editor_exports", `concat_ws('|', id, status, attempts)`, true},
		{"video_editor_assets", `concat_ws('|', id, status, name)`, true},
		{"video_editor_ai_jobs", `concat_ws('|', id, status, stage, completed_assets, selected_concept_id, retry_at)`, true},
		{"storyboard_exports", `concat_ws('|', id, status, output_storage_key)`, true},
	}},
	{"marketplace", []userEventTable{
		{"marketplace_contents", `id::text || updated_at::text`, true},
		{"tiktok_posts", `concat_ws('|', id, status, fail_reason)`, false},
	}},
}

// userEventQuery asks only the tables in has, and takes the user list args times.
func userEventQuery(has map[string]bool) (query string, args int, missing []string) {
	var parts []string
	for _, group := range userEventTables {
		for _, table := range group.tables {
			if !has[table.name] {
				missing = append(missing, table.name)
				continue
			}
			live := ""
			if table.deletes {
				live = " AND deleted_at IS NULL"
			}
			// The number of rows and the sum of their hashes: needs no order.
			parts = append(parts, `SELECT user_id::text AS "user", '`+group.topic+`' AS topic, '`+table.name+`' AS part, count(*) || ':' || sum(hashtextextended(`+table.state+`, 0)) AS version FROM `+table.name+` WHERE user_id IN ?`+live+` GROUP BY user_id`)
		}
	}
	parts = append(parts, `SELECT user_id::text AS "user", 'points' AS topic, 'balance' AS part, balance::text AS version FROM director_point_accounts WHERE user_id IN ?`)
	return strings.Join(parts, " UNION ALL ") + ` ORDER BY 1, 2, 3`, len(parts), missing
}

// UserEventRepository tells what changed for the users who have a page open.
type UserEventRepository struct {
	db    *gorm.DB
	mu    sync.Mutex
	query string
	args  int
}

func NewUserEventRepository(db *gorm.DB) *UserEventRepository { return &UserEventRepository{db: db} }

// prepare reads once which tables this database has. One that a migration has not made yet must
// not stop the events of all the others.
func (r *UserEventRepository) prepare(ctx context.Context) (string, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.query != "" {
		return r.query, r.args, nil
	}
	var names []string
	e := r.db.WithContext(ctx).Raw(`SELECT c.relname FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND NOT a.attisdropped
WHERE c.relkind IN ('r', 'p') AND pg_table_is_visible(c.oid) AND a.attname IN ('user_id', 'updated_at')
GROUP BY c.oid, c.relname HAVING count(*) = 2`).Scan(&names).Error
	if e != nil {
		return "", 0, wrapErr("user event tables", e)
	}
	has := make(map[string]bool, len(names))
	for _, name := range names {
		has[name] = true
	}
	query, args, missing := userEventQuery(has)
	if len(missing) > 0 {
		log.Printf("[events] not followed, missing in this database (run the migrations, then restart): %s", strings.Join(missing, ", "))
	}
	r.query, r.args = query, args
	return query, args, nil
}

// Versions returns, per user and topic, a text that differs once something in the topic changed.
// It is one query however many users are asked about.
func (r *UserEventRepository) Versions(ctx context.Context, users []uuid.UUID) (map[string]map[string]string, error) {
	out := make(map[string]map[string]string, len(users))
	if len(users) == 0 {
		return out, nil
	}
	query, n, e := r.prepare(ctx)
	if e != nil {
		return nil, e
	}
	args := make([]any, n)
	for i := range args {
		args[i] = users
	}
	var rows []struct{ User, Topic, Part, Version string }
	if e := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; e != nil {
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
