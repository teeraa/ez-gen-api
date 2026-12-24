package facade

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/google"
)

var (
	ErrGoogleUnavailable = errors.New("google sign-in unavailable")
	ErrGoogleRejected    = errors.New("google sign-in rejected")
	ErrGoogleUnverified  = errors.New("google email not verified")
	// ErrGoogleNotLinked: the email has an account here, and Google cannot prove this person owns it.
	ErrGoogleNotLinked = errors.New("google account cannot be linked by email")
	ErrSignupClosed    = errors.New("sign-up with a password is closed")
)

type googleSignIn interface {
	Configured() bool
	ClientID() string
	RedirectURL() string
	Exchange(ctx context.Context, code, verifier, nonce string) (*google.Identity, error)
}

// WithGoogle turns on "Sign in with Google". passwordSignup keeps new accounts with a password open
// next to it; while Google is not set up they are always open.
func (f *StudioFacade) WithGoogle(g googleSignIn, passwordSignup bool) *StudioFacade {
	f.google, f.passwordSignupClosed = g, !passwordSignup && g.Configured()
	return f
}

// WithTurnstile tells the sign-in pages to show the human check with this (public) site key.
func (f *StudioFacade) WithTurnstile(siteKey string) *StudioFacade {
	f.turnstileSiteKey = siteKey
	return f
}

// AuthOptions tells the sign-in pages what is offered. Nothing in it is secret.
func (f *StudioFacade) AuthOptions() dto.AuthOptionsDTO {
	out := dto.AuthOptionsDTO{PasswordSignup: !f.passwordSignupClosed, TurnstileSiteKey: f.turnstileSiteKey}
	if f.google != nil && f.google.Configured() {
		out.Google = &dto.GoogleOptionsDTO{ClientID: f.google.ClientID(), RedirectURL: f.google.RedirectURL()}
	}
	if f.facebook != nil && f.facebook.Configured() {
		out.Facebook = &dto.FacebookOptionsDTO{AppID: f.facebook.AppID(), RedirectURL: f.facebook.RedirectURL()}
	}
	return out
}

// GoogleSignIn finishes a Google sign-in: into the account already tied to it, the account with the
// same email, or a new one.
func (f *StudioFacade) GoogleSignIn(c context.Context, code, verifier, nonce string) (*dto.AuthDTO, error) {
	if f.google == nil || !f.google.Configured() {
		return nil, ErrGoogleUnavailable
	}
	id, e := f.google.Exchange(c, code, verifier, nonce)
	if errors.Is(e, google.ErrRejected) {
		log.Printf("auth: %v", e)
		return nil, ErrGoogleRejected
	} else if e != nil {
		return nil, e
	}
	u, e := f.googleUser(c, id)
	if errors.Is(e, ErrConflict) {
		// Two first sign-ins at once: the other one made the account.
		u, e = f.googleUser(c, id)
	}
	if e != nil {
		return nil, e
	}
	return f.issueSession(u)
}

func (f *StudioFacade) googleUser(c context.Context, id *google.Identity) (*models.User, error) {
	u, e := f.repo.UserByGoogleSub(c, id.Subject)
	if e == nil || !errors.Is(e, repo.ErrNotFound) {
		return u, e
	}
	if !id.EmailVerified {
		return nil, ErrGoogleUnverified
	}
	u, e = f.repo.UserByEmail(c, id.Email)
	if errors.Is(e, repo.ErrNotFound) {
		name := []rune(id.Name)
		if len(name) == 0 {
			name = []rune(strings.Split(id.Email, "@")[0])
		}
		now := time.Now()
		sub := id.Subject
		u = &models.User{Email: id.Email, DisplayName: string(name[:min(len(name), 100)]), Plan: "free", Role: "user", GoogleSub: &sub, EmailVerifiedAt: &now}
		return u, mapRepoErr(f.repo.CreateUser(c, u))
	} else if e != nil {
		return nil, e
	}
	if u.GoogleSub != nil || !id.Authoritative {
		return nil, ErrGoogleNotLinked
	}
	// Nobody checked who made an account with a password or Facebook. It may have been someone else,
	// waiting for the owner of the email: their password, Facebook link and sign-ins end here.
	u, e = f.repo.LinkGoogle(c, u.ID.String(), id.Subject, u.EmailVerifiedAt == nil)
	if e != nil {
		return nil, mapRepoErr(e)
	}
	f.sessions.forget(u.ID.String())
	log.Printf("auth: user %s linked to google", u.ID)
	return u, nil
}

// RenewSession signs the user in again after their other sign-ins were ended (a password change).
func (f *StudioFacade) RenewSession(c context.Context, userID string) (*dto.AuthDTO, error) {
	u, e := f.repo.UserByID(c, userID)
	if e != nil {
		return nil, mapRepoErr(e)
	}
	return f.issueSession(u)
}

// sessionCacheTTL is how long another API process may still accept an ended sign-in; the process that
// ended it stops at once.
const sessionCacheTTL = 30 * time.Second

const sessionCacheMax = 10000

// sessionCache keeps users' session versions so that not every request asks the database.
type sessionCache struct {
	mu   sync.Mutex
	seen map[string]sessionSeen
}

type sessionSeen struct {
	version int
	at      time.Time
}

func (s *sessionCache) get(user string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.seen[user]
	return v.version, ok && time.Since(v.at) < sessionCacheTTL
}

func (s *sessionCache) put(user string, version int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil || len(s.seen) >= sessionCacheMax {
		s.seen = map[string]sessionSeen{}
	}
	s.seen[user] = sessionSeen{version, time.Now()}
}

func (s *sessionCache) forget(user string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.seen, user)
}

// SessionValid reports whether a token issued at `version` still counts: the user exists and has not
// ended their sign-ins since.
func (f *StudioFacade) SessionValid(c context.Context, userID string, version int) (bool, error) {
	if have, ok := f.sessions.get(userID); ok && have == version {
		return true, nil
	}
	have, e := f.repo.SessionVersion(c, userID)
	if errors.Is(e, repo.ErrNotFound) {
		return false, nil
	} else if e != nil {
		return false, fmt.Errorf("session check: %w", e)
	}
	f.sessions.put(userID, have)
	return have == version, nil
}
