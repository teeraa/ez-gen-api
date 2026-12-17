package facade

import (
	"context"
	"errors"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"testing"
	"time"
)

type passwordRepoFake struct {
	repo.StudioRepository
	user    *models.User
	updated string
}

func (r *passwordRepoFake) UserByID(_ context.Context, id string) (*models.User, error) {
	if r.user == nil || r.user.ID.String() != id {
		return nil, repo.ErrNotFound
	}
	return r.user, nil
}
func (r *passwordRepoFake) UpdatePassword(_ context.Context, id string, hash string) error {
	if r.user == nil || r.user.ID.String() != id {
		return repo.ErrNotFound
	}
	r.updated = hash
	r.user.PasswordHash = &hash
	return nil
}

func TestChangePasswordVerifiesCurrentAndRotatesHash(t *testing.T) {
	t.Parallel()
	hash, _ := bcrypt.GenerateFromPassword([]byte("current-secret"), bcrypt.DefaultCost)
	s := string(hash)
	owner := uuid.New()
	for _, tc := range []struct {
		name, user, current, next string
		stored                    bool
		want                      error
	}{
		{"correct current rotates hash", owner.String(), "current-secret", "brand-new-secret", true, nil},
		{"wrong current rejected", owner.String(), "wrong-secret-xx", "brand-new-secret", false, ErrUnauthorized},
		{"unknown user is not found", uuid.NewString(), "current-secret", "brand-new-secret", false, ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := &passwordRepoFake{user: &models.User{Base: models.Base{ID: owner}, Email: "owner@example.com", PasswordHash: &s}}
			f := NewStudioFacade(r, nil, nil, nil, "fixture", time.Hour, "model", 3)
			err := f.ChangePassword(context.Background(), tc.user, tc.current, tc.next)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if tc.stored {
				if r.updated == "" || bcrypt.CompareHashAndPassword([]byte(r.updated), []byte(tc.next)) != nil {
					t.Fatal("new password was not hashed and stored")
				}
				if bcrypt.CompareHashAndPassword([]byte(r.updated), []byte(tc.current)) == nil {
					t.Fatal("old password still authenticates against the new hash")
				}
			} else if r.updated != "" {
				t.Fatal("password changed despite a failed request")
			}
		})
	}
}
