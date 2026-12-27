package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Whole-series exports: one row per series, written by the client request and by its job.

// SeriesExport reads the latest export of a series; nil when none was made.
func (r *FilmRepository) SeriesExport(c context.Context, seriesID, user string) (*models.FilmSeriesExport, error) {
	var x models.FilmSeriesExport
	e := r.db.WithContext(c).Where("series_id=? AND user_id=?", seriesID, user).First(&x).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &x, wrapErr("film series export", e)
}

// QueueSeriesExport replaces the series' export with a queued one. fn reads the current export (nil
// when none) and returns the new document and its job. A replayed key changes nothing.
func (r *FilmRepository) QueueSeriesExport(c context.Context, seriesID, user, key, hash string, fn func(*models.DirectorSeries, *models.FilmSeriesExport) ([]byte, *models.FilmJob, error)) error {
	return filmWrap("film series export queue", r.db.WithContext(c).Transaction(func(tx *gorm.DB) error {
		if e := filmLock(tx, user); e != nil {
			return e
		}
		target, found, e := filmReplay(tx, user, key, hash)
		if e != nil {
			return e
		}
		if found {
			if target != seriesID {
				return ErrFilmIdempotency
			}
			return nil
		}
		s, e := filmSeries(tx, seriesID, user)
		if e != nil {
			return e
		}
		var current *models.FilmSeriesExport
		var row models.FilmSeriesExport
		e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("series_id=? AND user_id=?", seriesID, user).First(&row).Error
		if e == nil {
			current = &row
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		doc, job, e := fn(s, current)
		if e != nil {
			return e
		}
		jobs := []models.FilmJob{*job}
		if e = filmCharge(tx, s.UserID, jobs); e != nil {
			return e
		}
		next := models.FilmSeriesExport{SeriesID: s.ID, UserID: s.UserID, Document: doc, UpdatedAt: time.Now()}
		if e = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "series_id"}}, DoUpdates: clause.AssignmentColumns([]string{"document", "updated_at"})}).Create(&next).Error; e != nil {
			return e
		}
		return filmReceipt(tx, s.UserID, key, hash, seriesID)
	}))
}

// ProgressSeriesExport updates the export while its job still holds the lease.
func (r *FilmRepository) ProgressSeriesExport(c context.Context, j *models.FilmJob, fn func([]byte) ([]byte, error)) error {
	return filmWrap("film series export progress", r.db.WithContext(c).Transaction(func(tx *gorm.DB) error {
		if e := filmLock(tx, j.UserID.String()); e != nil {
			return e
		}
		var n int64
		if e := r.leased(tx, j).Count(&n).Error; e != nil {
			return e
		}
		if n != 1 {
			return ErrConflict
		}
		return seriesExportWrite(tx, j.SeriesID, fn)
	}))
}

// CompleteSeriesExport ends a series export job and writes its result.
func (r *FilmRepository) CompleteSeriesExport(c context.Context, j *models.FilmJob, status string, fn func([]byte) ([]byte, error)) error {
	return wrapErr("film series export complete", r.db.WithContext(c).Transaction(func(tx *gorm.DB) error {
		if e := filmLock(tx, j.UserID.String()); e != nil {
			return e
		}
		if e := r.finish(tx, j, status, false); e != nil {
			return e
		}
		return seriesExportWrite(tx, j.SeriesID, fn)
	}))
}

func seriesExportWrite(tx *gorm.DB, seriesID uuid.UUID, fn func([]byte) ([]byte, error)) error {
	var row models.FilmSeriesExport
	e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("series_id=?", seriesID).First(&row).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil
	}
	if e != nil {
		return e
	}
	doc, e := fn(row.Document)
	if e != nil {
		return e
	}
	return tx.Model(&models.FilmSeriesExport{}).Where("series_id=?", seriesID).Updates(map[string]any{"document": doc, "updated_at": time.Now()}).Error
}
