package repositories

import (
	"context"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type StyleSampleRepository interface {
	List(ctx context.Context) ([]models.StyleSample, error)
	Save(ctx context.Context, sample *models.StyleSample) error
	Delete(ctx context.Context, style string) error
}

type styleSampleRepository struct{ db *gorm.DB }

func NewStyleSampleRepository(db *gorm.DB) StyleSampleRepository {
	return &styleSampleRepository{db: db}
}

func (r *styleSampleRepository) List(ctx context.Context) ([]models.StyleSample, error) {
	var rows []models.StyleSample
	err := r.db.WithContext(ctx).Find(&rows).Error
	return rows, wrapErr("list style samples", err)
}

func (r *styleSampleRepository) Save(ctx context.Context, sample *models.StyleSample) error {
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "style"}},
		DoUpdates: clause.AssignmentColumns([]string{"image_key", "prompt", "updated_by", "updated_at"}),
	}).Create(sample).Error
	return wrapErr("save style sample", err)
}

func (r *styleSampleRepository) Delete(ctx context.Context, style string) error {
	return wrapErr("delete style sample", r.db.WithContext(ctx).Where("style = ?", style).Delete(&models.StyleSample{}).Error)
}
