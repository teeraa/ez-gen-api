package facade

import (
	"context"
	"errors"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/facebook"
	"github.com/ez-gen/ez-gen-api/apps/services/google"
)

type facebookFake struct {
	id  *facebook.Identity
	err error
	off bool
}

func (g *facebookFake) Configured() bool    { return !g.off }
func (g *facebookFake) AppID() string       { return "app" }
func (g *facebookFake) RedirectURL() string { return "https://app.test/api/auth/facebook/callback" }
func (g *facebookFake) Exchange(context.Context, string) (*facebook.Identity, error) {
	return g.id, g.err
}

func TestFacebookSignInCreatesThenReuses(t *testing.T) {
	r, fb := &usersFake{}, &facebookFake{id: &facebook.Identity{Subject: "f1", Email: "a@x.test", Name: "เอ"}}
	f := signinFacade(r, &googleFake{off: true}).WithFacebook(fb)
	first, e := f.FacebookSignIn(context.Background(), "c")
	if e != nil || len(r.users) != 1 || first.User.Email != "a@x.test" || first.User.DisplayName != "เอ" || first.User.HasPassword || r.users[0].EmailVerifiedAt != nil {
		t.Fatalf("%+v %v", first, e)
	}
	// The account follows Facebook's id, also when the email is no longer shared.
	fb.id = &facebook.Identity{Subject: "f1"}
	again, e := f.FacebookSignIn(context.Background(), "c")
	if e != nil || len(r.users) != 1 || again.User.ID != first.User.ID {
		t.Fatalf("%+v %v", again, e)
	}
	if o := f.AuthOptions(); o.Google != nil || o.Facebook == nil || o.Facebook.AppID != "app" {
		t.Fatalf("%+v", o)
	}
}

func TestFacebookSignInRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		fb   *facebookFake
		want error
	}{
		"no email":                   {&facebookFake{id: &facebook.Identity{Subject: "f"}}, ErrFacebookNoEmail},
		"email of another account":   {&facebookFake{id: &facebook.Identity{Subject: "f", Email: "taken@x.test"}}, ErrFacebookNotLinked},
		"rejected by facebook":       {&facebookFake{err: facebook.ErrRejected}, ErrFacebookRejected},
		"facebook sign-in is not on": {&facebookFake{off: true}, ErrFacebookUnavailable},
	} {
		r := &usersFake{users: []*models.User{passwordUser("taken@x.test", "x")}}
		if _, e := signinFacade(r, &googleFake{}).WithFacebook(tc.fb).FacebookSignIn(context.Background(), "c"); !errors.Is(e, tc.want) || len(r.users) != 1 || r.users[0].FacebookID != nil {
			t.Errorf("%s: %v", name, e)
		}
	}
	f := signinFacade(&usersFake{}, &googleFake{})
	if _, e := f.FacebookSignIn(context.Background(), "c"); !errors.Is(e, ErrFacebookUnavailable) || f.AuthOptions().Facebook != nil {
		t.Errorf("never set up: %v", e)
	}
}

// Someone can put another person's email on Facebook and sign up here first. When the owner comes with
// Google, that Facebook account must lose its way in.
func TestGoogleLinkEndsAFacebookAccountsAccess(t *testing.T) {
	r, email := &usersFake{}, "owner@gmail.com"
	fb := &facebookFake{id: &facebook.Identity{Subject: "planted", Email: email}}
	f := signinFacade(r, &googleFake{id: &google.Identity{Subject: "g1", Email: email, EmailVerified: true, Authoritative: true}}).WithFacebook(fb)
	planted, e := f.FacebookSignIn(context.Background(), "c")
	if e != nil {
		t.Fatal(e)
	}
	owner, e := f.GoogleSignIn(context.Background(), "c", "v", "n")
	if e != nil || owner.User.ID != planted.User.ID {
		t.Fatalf("%+v %v", owner, e)
	}
	if ok, _ := f.SessionValid(context.Background(), planted.User.ID, tokenVersion(t, planted.AccessToken)); ok {
		t.Fatal("the facebook sign-in from before the link still counts")
	}
	if _, e = f.FacebookSignIn(context.Background(), "c"); !errors.Is(e, ErrFacebookNotLinked) {
		t.Fatalf("the facebook account still gets in: %v", e)
	}
}
