package models

import "time"

type User struct {
	Base
	PasswordHash *string `json:"-"`
	Role         string  `gorm:"not null;default:user"`
	Email        string  `gorm:"uniqueIndex;not null"`
	DisplayName  string
	Plan         string `gorm:"not null;default:'free'"`
	// GoogleSub is Google's id of the linked account; EmailVerifiedAt is when the email was proven to
	// be the user's (nil for accounts made with a password or Facebook).
	GoogleSub       *string
	EmailVerifiedAt *time.Time
	// FacebookID is the linked Facebook account's id for our Meta app.
	FacebookID *string
	// SessionVersion is in every access token; raising it ends all earlier sign-ins.
	SessionVersion int `gorm:"not null;default:0"`
}

func (User) TableName() string { return "users" }
