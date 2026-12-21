package repositories

import (
	"context"
	"errors"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// SoundRepository stores the Voice menu's music and sound-effect history, scoped to the owner.
type SoundRepository struct{ db *gorm.DB }

func NewSoundRepository(db *gorm.DB) *SoundRepository { return &SoundRepository{db: db} }

func (r *SoundRepository) FindSoundByRequest(ctx context.Context, userID, requestID uuid.UUID) (*models.SoundGeneration, error) {
	var row models.SoundGeneration
	if e := r.db.WithContext(ctx).Where("user_id = ? AND request_id = ?", userID, requestID).Take(&row).Error; e != nil {
		return nil, wrapErr("find sound by request", e)
	}
	return &row, nil
}

// CreateSound returns ErrConflict when the owner already used this requestId.
func (r *SoundRepository) CreateSound(ctx context.Context, row *models.SoundGeneration) error {
	e := r.db.WithContext(ctx).Create(row).Error
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "23505" || errors.Is(e, gorm.ErrDuplicatedKey) {
		return ErrConflict
	}
	return wrapErr("create sound", e)
}

func (r *SoundRepository) ListSounds(ctx context.Context, userID uuid.UUID, kind string, limit, offset int) ([]models.SoundGeneration, int64, error) {
	q := r.db.WithContext(ctx).Model(&models.SoundGeneration{}).Where("user_id = ? AND kind = ?", userID, kind).Session(&gorm.Session{})
	var total int64
	if e := q.Count(&total).Error; e != nil {
		return nil, 0, wrapErr("count sounds", e)
	}
	rows := []models.SoundGeneration{}
	if total == 0 {
		return rows, 0, nil
	}
	if e := q.Order("created_at DESC, id").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
		return nil, 0, wrapErr("list sounds", e)
	}
	return rows, total, nil
}

// DeleteSound soft-deletes; the stored audio is kept.
func (r *SoundRepository) DeleteSound(ctx context.Context, id, userID uuid.UUID) error {
	return affected("delete sound", r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&models.SoundGeneration{}))
}

// FindSound loads one of the owner's sounds (not deleted).
func (r *SoundRepository) FindSound(ctx context.Context, id, userID uuid.UUID) (*models.SoundGeneration, error) {
	var row models.SoundGeneration
	if e := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Take(&row).Error; e != nil {
		return nil, wrapErr("find sound", e)
	}
	return &row, nil
}
