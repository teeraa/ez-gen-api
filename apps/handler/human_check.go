package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"

	"github.com/ez-gen/ez-gen-api/apps/services/turnstile"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
)

// humanVerifier is Cloudflare Turnstile.
type humanVerifier interface {
	Configured() bool
	Verify(ctx context.Context, token, ip, action string) error
}

// humanCheck lets a form through only with a Turnstile token made for it (body field turnstileToken);
// it lets everything through while Turnstile is not set up. When Cloudflare cannot tell, openOnOutage
// decides: signing in stays possible (it has its own limits), making accounts does not.
func humanCheck(v humanVerifier, action string, openOnOutage bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if v == nil || !v.Configured() {
			return c.Next()
		}
		var body struct {
			Token string `json:"turnstileToken"`
		}
		_ = json.Unmarshal(c.Body(), &body)
		e := v.Verify(c.Context(), body.Token, c.IP(), action)
		switch {
		case e == nil:
			return c.Next()
		case errors.Is(e, turnstile.ErrFailed):
			return utils.Error(c, fiber.StatusForbidden, "HUMAN_CHECK_FAILED", "ยืนยันว่าไม่ใช่บอทไม่สำเร็จ กรุณารอให้ช่องตรวจสอบเสร็จแล้วลองอีกครั้ง", nil)
		}
		log.Printf("auth: human check for %s unavailable: %v", action, e)
		if openOnOutage {
			return c.Next()
		}
		return utils.Error(c, fiber.StatusServiceUnavailable, "HUMAN_CHECK_UNAVAILABLE", "ระบบตรวจสอบบอทขัดข้องชั่วคราว กรุณาลองใหม่ในอีกสักครู่", nil)
	}
}
