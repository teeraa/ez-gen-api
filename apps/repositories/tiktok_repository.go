package repositories

import (
	"context"
	"errors"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TikTokRepository stores connected TikTok accounts and the clips sent to them. Every method
// is scoped to the given user.
type TikTokRepository interface {
	FindAccount(ctx context.Context, userID uuid.UUID) (*models.TikTokAccount, error)
	// SaveAccount inserts or replaces the user's single account.
	SaveAccount(ctx context.Context, a *models.TikTokAccount) error
	DeleteAccount(ctx context.Context, userID uuid.UUID) error
	CreatePost(ctx context.Context, p *models.TikTokPost) error
	UpdatePost(ctx context.Context, id uuid.UUID, fields map[string]any) error
	FindPost(ctx context.Context, id, userID uuid.UUID) (*models.TikTokPost, error)
	ListPosts(ctx context.Context, contentID, userID uuid.UUID, limit int) ([]models.TikTokPost, error)
}

type tiktokRepository struct{ db *gorm.DB }

func NewTikTokRepository(db *gorm.DB) TikTokRepository { return &tiktokRepository{db: db} }

func (r *tiktokRepository) FindAccount(ctx context.Context, userID uuid.UUID) (*models.TikTokAccount, error) {
	var a models.TikTokAccount
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *tiktokRepository) SaveAccount(ctx context.Context, a *models.TikTokAccount) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"open_id", "display_name", "avatar_url", "scopes",
			"access_token_enc", "access_expires_at", "refresh_token_enc", "refresh_expires_at", "updated_at"}),
	}).Create(a).Error
}

func (r *tiktokRepository) DeleteAccount(ctx context.Context, userID uuid.UUID) error {
	return r.db.WithContext(ctx).Where("user_id = ?", userID).Delete(&models.TikTokAccount{}).Error
}

func (r *tiktokRepository) CreatePost(ctx context.Context, p *models.TikTokPost) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Create(p).Error
}

func (r *tiktokRepository) UpdatePost(ctx context.Context, id uuid.UUID, fields map[string]any) error {
	return r.db.WithContext(ctx).Model(&models.TikTokPost{}).Where("id = ?", id).Updates(fields).Error
}

func (r *tiktokRepository) FindPost(ctx context.Context, id, userID uuid.UUID) (*models.TikTokPost, error) {
	var p models.TikTokPost
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *tiktokRepository) ListPosts(ctx context.Context, contentID, userID uuid.UUID, limit int) ([]models.TikTokPost, error) {
	rows := []models.TikTokPost{}
	err := r.db.WithContext(ctx).Where("content_id = ? AND user_id = ?", contentID, userID).
		Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
