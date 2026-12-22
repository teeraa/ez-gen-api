package models

import (
	"time"

	"github.com/google/uuid"
)

// StyleSample is the admin-chosen picture of one art style in the series style picker.
type StyleSample struct {
	Style     string `gorm:"primaryKey"`
	ImageKey  string `gorm:"not null"`
	Prompt    string `gorm:"not null;default:''"`
	UpdatedBy *uuid.UUID
	UpdatedAt time.Time
}

func (StyleSample) TableName() string { return "style_samples" }
