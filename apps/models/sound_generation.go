package models

import "github.com/google/uuid"

// SoundGeneration is a Voice-menu music track or sound effect made with seed-audio.
type SoundGeneration struct {
	Base
	UserID        uuid.UUID `gorm:"type:uuid;not null;index"`
	RequestID     uuid.UUID `gorm:"column:request_id;type:uuid;not null"`
	Kind          string    `gorm:"not null"`
	Model         string    `gorm:"not null"`
	Prompt        string    `gorm:"not null"`
	Genre         string    `gorm:"not null;default:''"`
	Mood          string    `gorm:"not null;default:''"`
	TargetSeconds int       `gorm:"column:target_seconds;not null"`
	AudioKey      string    `gorm:"column:audio_key;not null"`
	SizeBytes     int64     `gorm:"column:size_bytes;not null;default:0"`
	Duration      float64   `gorm:"not null;default:0"`
}

func (SoundGeneration) TableName() string { return "sound_generations" }
