package facade

import (
	"context"
	"errors"
	"log"
	"strings"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/facebook"
)

var (
	ErrFacebookUnavailable = errors.New("facebook sign-in unavailable")
	ErrFacebookRejected    = errors.New("facebook sign-in rejected")
	ErrFacebookNoEmail     = errors.New("facebook gave no email")
	// ErrFacebookNotLinked: the email has an account here, and Facebook cannot prove who owns it.
	ErrFacebookNotLinked = errors.New("facebook account cannot be linked by email")
)

type facebookSignIn interface {
	Configured() bool
	AppID() string
	RedirectURL() string
	Exchange(ctx context.Context, code string) (*facebook.Identity, error)
}

// WithFacebook turns on "Log in with Facebook".
func (f *StudioFacade) WithFacebook(fb facebookSignIn) *StudioFacade {
	f.facebook = fb
	return f
}

// FacebookSignIn finishes a Facebook sign-in: into the account already tied to it, or a new one.
func (f *StudioFacade) FacebookSignIn(c context.Context, code string) (*dto.AuthDTO, error) {
	if f.facebook == nil || !f.facebook.Configured() {
		return nil, ErrFacebookUnavailable
	}
	id, e := f.facebook.Exchange(c, code)
	if errors.Is(e, facebook.ErrRejected) {
		log.Printf("auth: %v", e)
		return nil, ErrFacebookRejected
	} else if e != nil {
		return nil, e
	}
	u, e := f.facebookUser(c, id)
	if errors.Is(e, ErrConflict) {
		// Two first sign-ins at once: the other one made the account.
		u, e = f.facebookUser(c, id)
	}
	if e != nil {
		return nil, e
	}
	return f.issueSession(u)
}

func (f *StudioFacade) facebookUser(c context.Context, id *facebook.Identity) (*models.User, error) {
	u, e := f.repo.UserByFacebookID(c, id.Subject)
	if e == nil || !errors.Is(e, repo.ErrNotFound) {
		return u, e
	}
	if id.Email == "" {
		return nil, ErrFacebookNoEmail
	}
	// Facebook does not say whether an email was verified: signing in to an existing account by it
	// would let anyone who types that email on Facebook take the account over.
	if _, e = f.repo.UserByEmail(c, id.Email); e == nil {
		return nil, ErrFacebookNotLinked
	} else if !errors.Is(e, repo.ErrNotFound) {
		return nil, e
	}
	name := []rune(id.Name)
	if len(name) == 0 {
		name = []rune(strings.Split(id.Email, "@")[0])
	}
	sub := id.Subject
	// EmailVerifiedAt stays nil, so the email's owner can still claim the account with Google.
	u = &models.User{Email: id.Email, DisplayName: string(name[:min(len(name), 100)]), Plan: "free", Role: "user", FacebookID: &sub}
	return u, mapRepoErr(f.repo.CreateUser(c, u))
}
