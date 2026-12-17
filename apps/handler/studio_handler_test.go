package handler

import (
	"context"
	"encoding/json"
	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type searchRepository struct {
	repo.StudioRepository
	search string
	calls  int
}

func (r *searchRepository) Assets(_ context.Context, _, _, search string, _, _ int) ([]models.LibraryAsset, int64, error) {
	r.search = search
	r.calls++
	return []models.LibraryAsset{}, 0, nil
}
func TestAssetSearchLimitCountsThaiCharacters(t *testing.T) {
	for _, tc := range []struct {
		name        string
		count, want int
	}{{"one hundred Thai characters", 100, 200}, {"boundary two hundred Thai characters", 200, 200}, {"over two hundred Thai characters", 201, 400}} {
		t.Run(tc.name, func(t *testing.T) {
			r := &searchRepository{}
			facade := facade.NewStudioFacade(r, nil, nil, nil, "fixture", time.Hour, "", 3)
			h := NewStudioHandler(facade, 10)
			app := fiber.New()
			app.Use(func(c *fiber.Ctx) error { c.Locals("userID", "fixture-user"); return c.Next() })
			h.RegisterRoutes(app)
			search := strings.Repeat("ก", tc.count)
			response, e := app.Test(httptest.NewRequest("GET", "/assets?search="+url.QueryEscape(search), nil))
			if e != nil {
				t.Fatal(e)
			}
			defer response.Body.Close()
			if response.StatusCode != tc.want {
				t.Fatalf("Thai runes=%d bytes=%d status=%d want=%d", tc.count, len(search), response.StatusCode, tc.want)
			}
			if tc.want == 200 {
				if r.calls != 1 || r.search != search {
					t.Fatalf("valid search not passed intact to repository: calls=%d", r.calls)
				}
			} else if r.calls != 0 {
				t.Fatal("over-limit search reached repository")
			}
		})
	}
}

type passwordRepository struct {
	repo.StudioRepository
	user    *models.User
	updated string
}

func (r *passwordRepository) UserByID(_ context.Context, id string) (*models.User, error) {
	if r.user == nil || r.user.ID.String() != id {
		return nil, repo.ErrNotFound
	}
	return r.user, nil
}
func (r *passwordRepository) UpdatePassword(_ context.Context, id string, hash string) error {
	r.updated = hash
	return nil
}
func TestChangePasswordEndpoint(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("current-secret"), bcrypt.DefaultCost)
	s := string(hash)
	owner := uuid.New()
	for _, tc := range []struct {
		name, body string
		want       int
		rotated    bool
	}{
		{"rotates on correct current password", `{"currentPassword":"current-secret","newPassword":"brand-new-secret"}`, 200, true},
		{"wrong current password is unauthorized", `{"currentPassword":"wrong-secret-xx","newPassword":"brand-new-secret"}`, 401, false},
		{"short new password is rejected", `{"currentPassword":"current-secret","newPassword":"tooshort"}`, 400, false},
		{"unchanged password is rejected", `{"currentPassword":"current-secret","newPassword":"current-secret"}`, 400, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &passwordRepository{user: &models.User{Base: models.Base{ID: owner}, Email: "owner@example.com", PasswordHash: &s}}
			f := facade.NewStudioFacade(r, nil, nil, nil, "fixture", time.Hour, "", 3)
			h := NewStudioHandler(f, 10)
			app := fiber.New()
			app.Use(func(c *fiber.Ctx) error { c.Locals("userID", owner.String()); return c.Next() })
			h.RegisterRoutes(app)
			req := httptest.NewRequest("POST", "/auth/change-password", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			response, e := app.Test(req, -1)
			if e != nil {
				t.Fatal(e)
			}
			defer response.Body.Close()
			if response.StatusCode != tc.want {
				t.Fatalf("status=%d want=%d", response.StatusCode, tc.want)
			}
			if (r.updated != "") != tc.rotated {
				t.Fatalf("hash rotation=%t want=%t", r.updated != "", tc.rotated)
			}
		})
	}
}
func TestCharacterReferenceUnavailableHasDedicatedSafe503(t *testing.T) {
	app := fiber.New()
	app.Post("/image-jobs", func(c *fiber.Ctx) error { return studioError(c, facade.ErrCharacterReferenceUnavailable) })
	response, err := app.Test(httptest.NewRequest("POST", "/image-jobs", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var body struct {
		Message string `json:"message"`
		Payload struct {
			ErrorCode string `json:"errorCode"`
		} `json:"payload"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 503 || body.Payload.ErrorCode != "CHARACTER_REFERENCE_UNAVAILABLE" || !strings.Contains(body.Message, "ข้อความอย่างเดียว") {
		t.Fatalf("wrong unavailable response: %d %+v", response.StatusCode, body)
	}
}
