package models

import (
	"time"

	"github.com/google/uuid"
)

// ShowcaseItem is an admin-curated video shown on the public landing page.
type ShowcaseItem struct {
	ID uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	// JobID is a video_generation_jobs row; FilmProjectID + FilmShotID is one shot clip of a
	// film-menu episode; MediaKey is a file an admin uploaded (exactly one source is set).
	JobID         *uuid.UUID `gorm:"type:uuid;uniqueIndex"`
	FilmProjectID *uuid.UUID `gorm:"type:uuid"`
	FilmShotID    *string
	// Uploaded files keep their own media facts (jobs and film shots read them from the source).
	MediaKey        *string
	MediaType       *string // video | image
	AspectRatio     *string
	DurationSeconds *int
	Title           string `gorm:"not null"`
	Subtitle        *string
	Slot            string     `gorm:"not null;default:reel"`
	SortOrder       int        `gorm:"not null;default:0"`
	IsActive        bool       `gorm:"not null;default:true"`
	CreatedBy       *uuid.UUID `gorm:"type:uuid"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (ShowcaseItem) TableName() string { return "showcase_items" }
