package models

import (
	"time"

	"github.com/google/uuid"
)

// TikTokAccount is a user's connected TikTok account. Token columns hold AES-GCM ciphertext.
type TikTokAccount struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID           uuid.UUID `gorm:"type:uuid;not null"`
	OpenID           string    `gorm:"column:open_id;not null"`
	DisplayName      string    `gorm:"column:display_name;not null;default:''"`
	AvatarURL        string    `gorm:"column:avatar_url;not null;default:''"`
	Scopes           string    `gorm:"not null;default:''"`
	AccessTokenEnc   string    `gorm:"column:access_token_enc;not null"`
	AccessExpiresAt  time.Time `gorm:"column:access_expires_at;not null"`
	RefreshTokenEnc  string    `gorm:"column:refresh_token_enc;not null"`
	RefreshExpiresAt time.Time `gorm:"column:refresh_expires_at;not null"`
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (TikTokAccount) TableName() string { return "tiktok_accounts" }

// TikTokPost is a promo clip sent to TikTok. Status is 'uploading' until TikTok has the file,
// then TikTok's own status string.
type TikTokPost struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID     uuid.UUID `gorm:"type:uuid;not null"`
	ContentID  uuid.UUID `gorm:"type:uuid;not null"`
	OpenID     string    `gorm:"column:open_id;not null"`
	Mode       string    `gorm:"not null;default:'inbox'"`
	PublishID  string    `gorm:"column:publish_id;not null;default:''"`
	Status     string    `gorm:"not null;default:'uploading'"`
	FailReason string    `gorm:"column:fail_reason;not null;default:''"`
	// PostInfo is the Direct Post metadata the creator chose (tiktok.DirectPost as JSON); nil for inbox.
	PostInfo  []byte `gorm:"column:post_info;type:jsonb"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (TikTokPost) TableName() string { return "tiktok_posts" }
