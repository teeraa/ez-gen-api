package facade

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/google"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type googleFake struct {
	id  *google.Identity
	err error
	off bool
}

func (g *googleFake) Configured() bool    { return !g.off }
func (g *googleFake) ClientID() string    { return "client" }
func (g *googleFake) RedirectURL() string { return "https://app.test/api/auth/google/callback" }
func (g *googleFake) Exchange(context.Context, string, string, string) (*google.Identity, error) {
	return g.id, g.err
}

type usersFake struct {
	repo.StudioRepository
	users   []*models.User
	lookups int
}

func (r *usersFake) find(ok func(*models.User) bool) (*models.User, error) {
	for _, u := range r.users {
		if ok(u) {
			return u, nil
		}
	}
	return nil, repo.ErrNotFound
}
func (r *usersFake) UserByGoogleSub(_ context.Context, sub string) (*models.User, error) {
	return r.find(func(u *models.User) bool { return u.GoogleSub != nil && *u.GoogleSub == sub })
}
func (r *usersFake) UserByFacebookID(_ context.Context, id string) (*models.User, error) {
	return r.find(func(u *models.User) bool { return u.FacebookID != nil && *u.FacebookID == id })
}
func (r *usersFake) UserByEmail(_ context.Context, email string) (*models.User, error) {
	return r.find(func(u *models.User) bool { return u.Email == email })
}
func (r *usersFake) UserByID(_ context.Context, id string) (*models.User, error) {
	return r.find(func(u *models.User) bool { return u.ID.String() == id })
}
func (r *usersFake) CreateUser(_ context.Context, u *models.User) error {
	u.ID = uuid.New()
	r.users = append(r.users, u)
	return nil
}
func (r *usersFake) LinkGoogle(c context.Context, id, sub string, reset bool) (*models.User, error) {
	u, e := r.UserByID(c, id)
	if e != nil || u.GoogleSub != nil {
		return nil, repo.ErrConflict
	}
	now := time.Now()
	u.GoogleSub, u.EmailVerifiedAt = &sub, &now
	if reset {
		u.PasswordHash, u.FacebookID, u.SessionVersion = nil, nil, u.SessionVersion+1
	}
	return u, nil
}
func (r *usersFake) UpdatePassword(c context.Context, id, hash string) error {
	u, e := r.UserByID(c, id)
	if e == nil {
		u.PasswordHash, u.SessionVersion = &hash, u.SessionVersion+1
	}
	return e
}
func (r *usersFake) SessionVersion(c context.Context, id string) (int, error) {
	r.lookups++
	u, e := r.UserByID(c, id)
	if e != nil {
		return 0, e
	}
	return u.SessionVersion, nil
}

const signinSecret = "test-fixture-secret-at-least-32-bytes"

func signinFacade(r *usersFake, g *googleFake) *StudioFacade {
	return NewStudioFacade(r, nil, nil, nil, signinSecret, time.Hour, "", 3).WithGoogle(g, false)
}

func passwordUser(email, password string) *models.User {
	h, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	s := string(h)
	return &models.User{Base: models.Base{ID: uuid.New()}, Email: email, Plan: "free", Role: "user", PasswordHash: &s}
}

func tokenVersion(t *testing.T, token string) int {
	t.Helper()
	claims := jwt.MapClaims{}
	if _, e := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return []byte(signinSecret), nil }); e != nil {
		t.Fatal(e)
	}
	return int(claims["sv"].(float64))
}

func TestGoogleSignInCreatesThenReuses(t *testing.T) {
	r, g := &usersFake{}, &googleFake{id: &google.Identity{Subject: "g1", Email: "a@gmail.com", EmailVerified: true, Authoritative: true, Name: "เอ"}}
	f := signinFacade(r, g)
	first, e := f.GoogleSignIn(context.Background(), "c", "v", "n")
	if e != nil || len(r.users) != 1 || first.User.Email != "a@gmail.com" || first.User.DisplayName != "เอ" || first.User.HasPassword || r.users[0].EmailVerifiedAt == nil {
		t.Fatalf("%+v %v", first, e)
	}
	// The account follows Google's id, also when the email there changes.
	g.id = &google.Identity{Subject: "g1", Email: "new@gmail.com", EmailVerified: true, Authoritative: true}
	again, e := f.GoogleSignIn(context.Background(), "c", "v", "n")
	if e != nil || len(r.users) != 1 || again.User.ID != first.User.ID {
		t.Fatalf("%+v %v", again, e)
	}
}

func TestGoogleLinkEndsAnUnverifiedAccountsPassword(t *testing.T) {
	u := passwordUser("a@gmail.com", "planted-password")
	r := &usersFake{users: []*models.User{u}}
	f := signinFacade(r, &googleFake{id: &google.Identity{Subject: "g1", Email: "a@gmail.com", EmailVerified: true, Authoritative: true}})
	planted, e := f.Authenticate(context.Background(), requests.AuthRequest{Email: "a@gmail.com", Password: "planted-password"}, false)
	if e != nil {
		t.Fatal(e)
	}
	id := u.ID.String()
	if ok, _ := f.SessionValid(context.Background(), id, tokenVersion(t, planted.AccessToken)); !ok {
		t.Fatal("the password sign-in should work before the link")
	}
	owner, e := f.GoogleSignIn(context.Background(), "c", "v", "n")
	if e != nil || owner.User.ID != id {
		t.Fatalf("%+v %v", owner, e)
	}
	if ok, _ := f.SessionValid(context.Background(), id, tokenVersion(t, planted.AccessToken)); ok {
		t.Fatal("a sign-in from before the link still counts")
	}
	if ok, _ := f.SessionValid(context.Background(), id, tokenVersion(t, owner.AccessToken)); !ok {
		t.Fatal("the owner's sign-in must count")
	}
	if _, e = f.Authenticate(context.Background(), requests.AuthRequest{Email: "a@gmail.com", Password: "planted-password"}, false); !errors.Is(e, ErrUnauthorized) {
		t.Fatalf("the old password still works: %v", e)
	}
}

func TestGoogleSignInRefusals(t *testing.T) {
	linked := passwordUser("linked@gmail.com", "x")
	other := "other-google"
	linked.GoogleSub = &other
	for name, tc := range map[string]struct {
		id   *google.Identity
		err  error
		want error
	}{
		"unverified email":           {&google.Identity{Subject: "g", Email: "n@x.test"}, nil, ErrGoogleUnverified},
		"email google does not run":  {&google.Identity{Subject: "g", Email: "a@hotmail.test", EmailVerified: true}, nil, ErrGoogleNotLinked},
		"already on another account": {&google.Identity{Subject: "g", Email: "linked@gmail.com", EmailVerified: true, Authoritative: true}, nil, ErrGoogleNotLinked},
		"rejected by google":         {nil, google.ErrRejected, ErrGoogleRejected},
	} {
		r := &usersFake{users: []*models.User{linked, passwordUser("a@hotmail.test", "x")}}
		if _, e := signinFacade(r, &googleFake{id: tc.id, err: tc.err}).GoogleSignIn(context.Background(), "c", "v", "n"); !errors.Is(e, tc.want) || len(r.users) != 2 {
			t.Errorf("%s: %v", name, e)
		}
	}
	if _, e := signinFacade(&usersFake{}, &googleFake{off: true}).GoogleSignIn(context.Background(), "c", "v", "n"); !errors.Is(e, ErrGoogleUnavailable) {
		t.Errorf("off: %v", e)
	}
}

func TestPasswordSignupClosesOnlyWithGoogle(t *testing.T) {
	in := requests.AuthRequest{Email: "a@x.test", Password: "long-enough-password"}
	if _, e := signinFacade(&usersFake{}, &googleFake{}).Authenticate(context.Background(), in, true); !errors.Is(e, ErrSignupClosed) {
		t.Fatalf("with google: %v", e)
	}
	f := signinFacade(&usersFake{}, &googleFake{off: true})
	if _, e := f.Authenticate(context.Background(), in, true); e != nil || !f.AuthOptions().PasswordSignup || f.AuthOptions().Google != nil {
		t.Fatalf("without google: %v", e)
	}
}

func TestPasswordChangeEndsEarlierSignIns(t *testing.T) {
	u := passwordUser("a@x.test", "current-secret")
	r := &usersFake{users: []*models.User{u}}
	f, id := signinFacade(r, &googleFake{}), u.ID.String()
	for range 3 {
		if ok, e := f.SessionValid(context.Background(), id, 0); !ok || e != nil {
			t.Fatal(ok, e)
		}
	}
	if r.lookups != 1 {
		t.Fatalf("asked the database %d times", r.lookups)
	}
	if e := f.ChangePassword(context.Background(), id, "current-secret", "brand-new-secret"); e != nil {
		t.Fatal(e)
	}
	renewed, e := f.RenewSession(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	if ok, _ := f.SessionValid(context.Background(), id, 0); ok {
		t.Fatal("the old sign-in still counts")
	}
	if ok, _ := f.SessionValid(context.Background(), id, tokenVersion(t, renewed.AccessToken)); !ok {
		t.Fatal("the renewed sign-in must count")
	}
	if ok, e := f.SessionValid(context.Background(), uuid.NewString(), 0); ok || e != nil {
		t.Fatalf("unknown user: %v %v", ok, e)
	}
}
