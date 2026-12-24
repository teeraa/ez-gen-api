package handler

import (
	"encoding/json"
	"errors"
	f "github.com/ez-gen/ez-gen-api/apps/facade"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/google/uuid"
	"log"
	"strings"
	"time"
	"unicode/utf8"
)

type StudioHandler struct {
	facade        *f.StudioFacade
	jobsPerMinute int
	human         humanVerifier
}

func NewStudioHandler(facade *f.StudioFacade, jobsPerMinute int) *StudioHandler {
	if jobsPerMinute < 1 {
		jobsPerMinute = 10
	}
	return &StudioHandler{facade: facade, jobsPerMinute: jobsPerMinute}
}

// WithHumanCheck asks for a Turnstile token on the password sign-in and sign-up forms. Google and
// Facebook sign-in have their own checks.
func (h *StudioHandler) WithHumanCheck(v humanVerifier) *StudioHandler {
	h.human = v
	return h
}
func (h *StudioHandler) RegisterAuth(r fiber.Router) {
	perIP, perEmail := authLimiters()
	r.Post("/auth/register", perIP, humanCheck(h.human, "signup", false), h.register)
	// Before perEmail, so that scripts failing the check cannot lock an owner out of their account.
	r.Post("/auth/login", perIP, humanCheck(h.human, "login", true), perEmail, h.login)
	r.Post("/auth/google", perIP, h.google)
	r.Post("/auth/facebook", perIP, h.facebook)
	r.Get("/auth/options", func(c *fiber.Ctx) error { return utils.Success(c, 200, h.facade.AuthOptions()) })
}

// authLimiters returns a per-visitor-IP limit for sign-in and sign-up, and a per-email
// limit on failed sign-ins so password guessing is bounded even across many IPs.
func authLimiters() (perIP, perEmail fiber.Handler) {
	perIP = limiter.New(limiter.Config{Max: 10, Expiration: time.Minute, LimitReached: func(c *fiber.Ctx) error {
		return utils.Error(c, 429, "RATE_LIMITED", "เข้าสู่ระบบบ่อยเกินไป กรุณารอสักครู่แล้วลองอีกครั้ง", nil)
	}})
	perEmail = limiter.New(limiter.Config{Max: 10, Expiration: 15 * time.Minute, KeyGenerator: authEmailKey, SkipSuccessfulRequests: true, LimitReached: func(c *fiber.Ctx) error {
		return utils.Error(c, 429, "RATE_LIMITED", "ใส่รหัสผ่านผิดหลายครั้ง กรุณารอ 15 นาทีแล้วลองอีกครั้ง", nil)
	}})
	return perIP, perEmail
}

func authEmailKey(c *fiber.Ctx) string {
	var body struct {
		Email string `json:"email"`
	}
	_ = json.Unmarshal(c.Body(), &body)
	return "login:" + strings.ToLower(strings.TrimSpace(body.Email))
}
func (h *StudioHandler) RegisterRoutes(r fiber.Router) {
	r.Get("/auth/me", h.me)
	r.Post("/auth/change-password", limiter.New(limiter.Config{Max: 10, Expiration: 15 * time.Minute, SkipSuccessfulRequests: true, KeyGenerator: func(c *fiber.Ctx) string { return "pwd:" + c.Locals("userID").(string) }, LimitReached: func(c *fiber.Ctx) error {
		return utils.Error(c, 429, "RATE_LIMITED", "เปลี่ยนรหัสผ่านไม่สำเร็จหลายครั้ง กรุณารอ 15 นาทีแล้วลองอีกครั้ง", nil)
	}}), h.changePassword)
	r.Get("/image-capabilities", h.capabilities)
	r.Post("/image-jobs", limiter.New(limiter.Config{Max: h.jobsPerMinute, Expiration: time.Minute, KeyGenerator: func(c *fiber.Ctx) string { return c.Locals("userID").(string) }, LimitReached: func(c *fiber.Ctx) error {
		return utils.Error(c, 429, "RATE_LIMITED", "ส่งคำขอสร้างภาพบ่อยเกินไป กรุณารอหนึ่งนาทีแล้วลองอีกครั้ง", nil)
	}}), h.image)
	r.Post("/assets", h.createAsset)
	r.Get("/assets", h.listAssets)
	r.Get("/assets/:id", h.asset)
	r.Put("/assets/:id", h.updateAsset)
	r.Delete("/assets/:id", h.deleteAsset)
}
func studioError(c *fiber.Ctx, e error) error {
	if r, ok := insufficientPoints(c, e); ok {
		return r
	}
	switch {
	case errors.Is(e, f.ErrUnauthorized):
		return utils.Error(c, 401, "UNAUTHORIZED", "อีเมลหรือรหัสผ่านไม่ถูกต้อง", nil)
	case errors.Is(e, f.ErrNotFound):
		return utils.Error(c, 404, "NOT_FOUND", "ไม่พบข้อมูลที่ต้องการ", nil)
	case errors.Is(e, f.ErrConflict):
		return utils.Error(c, 409, "CONFLICT", "มีข้อมูลนี้อยู่แล้ว", nil)
	case errors.Is(e, f.ErrValidation):
		return utils.Error(c, 400, "VALIDATION_ERROR", "ข้อมูลไม่ถูกต้อง กรุณาตรวจสอบอีกครั้ง", nil)
	case errors.Is(e, f.ErrAssetSource):
		return utils.Error(c, 409, "ASSET_SOURCE_NOT_READY", "กรุณาเลือกภาพที่สร้างเสร็จแล้วหรือภาพอัปโหลดที่ยังใช้งานได้", nil)
	case errors.Is(e, f.ErrCharacterReferenceUnavailable):
		return utils.Error(c, 503, "CHARACTER_REFERENCE_UNAVAILABLE", "ยังไม่พร้อมวิเคราะห์ภาพอ้างอิงตัวละคร กรุณาติดต่อผู้ดูแลระบบหรือลองสร้างจากข้อความอย่างเดียว", nil)
	case errors.Is(e, f.ErrImageUnavailable):
		return utils.Error(c, 503, "IMAGE_UNAVAILABLE", "กรุณาติดต่อผู้ดูแลระบบเพื่อตั้งค่าบริการสร้างภาพและเปิดใช้งานโมเดล", nil)
	case errors.Is(e, f.ErrIdempotencyMismatch):
		return utils.Error(c, 409, "IDEMPOTENCY_CONFLICT", "รหัสคำขอนี้ใช้กับข้อมูลอื่นไปแล้ว กรุณาส่งคำขอใหม่", nil)
	case errors.Is(e, f.ErrRateLimit):
		return utils.Error(c, 429, "RATE_LIMITED", "กรุณารอให้งานสร้างภาพที่กำลังทำอยู่เสร็จก่อน", nil)
	case errors.Is(e, f.ErrImageExpired):
		return utils.Error(c, 422, "IMAGE_EXPIRED", "กรุณาอัปโหลดภาพอ้างอิงใหม่", nil)
	default:
		return utils.Error(c, 500, "INTERNAL_ERROR", "ดำเนินการไม่สำเร็จ กรุณาลองอีกครั้ง", nil)
	}
}
func parseStudio(c *fiber.Ctx, out any) error {
	if e := c.BodyParser(out); e != nil {
		return e
	}
	if errs := validateRequest(out); errs != nil {
		return errors.New("validation")
	}
	return nil
}
func (h *StudioHandler) auth(c *fiber.Ctx, register bool) error {
	var r req.AuthRequest
	if parseStudio(c, &r) != nil || (len([]byte(r.Password)) > 72 || len([]byte(r.Password)) < 10) {
		return utils.Error(c, 400, "VALIDATION_ERROR", "กรุณากรอกอีเมลให้ถูกต้อง และใช้รหัสผ่านอย่างน้อย 10 ตัวอักษร โดยมีขนาดไม่เกิน 72 ไบต์", nil)
	}
	d, e := h.facade.Authenticate(c.Context(), r, register)
	if errors.Is(e, f.ErrSignupClosed) {
		return utils.Error(c, 403, "SIGNUP_CLOSED", "ปิดรับสมัครด้วยรหัสผ่านแล้ว กรุณาสมัครด้วยปุ่มอื่นในหน้าสมัครสมาชิก", nil)
	}
	if e != nil {
		return studioError(c, e)
	}
	status := 200
	if register {
		status = 201
	}
	c.Set("Cache-Control", "no-store")
	return utils.Success(c, status, d)
}
func (h *StudioHandler) google(c *fiber.Ctx) error {
	var r req.GoogleSignInRequest
	if parseStudio(c, &r) != nil {
		return utils.Error(c, 400, "VALIDATION_ERROR", "ข้อมูลไม่ถูกต้อง กรุณาเข้าสู่ระบบด้วย Google อีกครั้ง", nil)
	}
	d, e := h.facade.GoogleSignIn(c.Context(), r.Code, r.CodeVerifier, r.Nonce)
	switch {
	case e == nil:
		c.Set("Cache-Control", "no-store")
		return utils.Success(c, 200, d)
	case errors.Is(e, f.ErrGoogleUnavailable):
		return utils.Error(c, 503, "GOOGLE_UNAVAILABLE", "ยังไม่ได้เปิดใช้การเข้าสู่ระบบด้วย Google", nil)
	case errors.Is(e, f.ErrGoogleRejected):
		return utils.Error(c, 401, "GOOGLE_REJECTED", "ยืนยันตัวตนกับ Google ไม่สำเร็จ กรุณาลองอีกครั้ง", nil)
	case errors.Is(e, f.ErrGoogleUnverified):
		return utils.Error(c, 403, "GOOGLE_EMAIL_UNVERIFIED", "บัญชี Google นี้ยังไม่ได้ยืนยันอีเมล", nil)
	case errors.Is(e, f.ErrGoogleNotLinked):
		return utils.Error(c, 409, "GOOGLE_NOT_LINKED", "อีเมลนี้มีบัญชีอยู่แล้วและผูกกับ Google บัญชีนี้ไม่ได้ กรุณาเข้าสู่ระบบด้วยวิธีเดิม", nil)
	}
	log.Printf("auth: google sign-in failed: %v", e)
	return studioError(c, e)
}
func (h *StudioHandler) facebook(c *fiber.Ctx) error {
	var r req.FacebookSignInRequest
	if parseStudio(c, &r) != nil {
		return utils.Error(c, 400, "VALIDATION_ERROR", "ข้อมูลไม่ถูกต้อง กรุณาเข้าสู่ระบบด้วย Facebook อีกครั้ง", nil)
	}
	d, e := h.facade.FacebookSignIn(c.Context(), r.Code)
	switch {
	case e == nil:
		c.Set("Cache-Control", "no-store")
		return utils.Success(c, 200, d)
	case errors.Is(e, f.ErrFacebookUnavailable):
		return utils.Error(c, 503, "FACEBOOK_UNAVAILABLE", "ยังไม่ได้เปิดใช้การเข้าสู่ระบบด้วย Facebook", nil)
	case errors.Is(e, f.ErrFacebookRejected):
		return utils.Error(c, 401, "FACEBOOK_REJECTED", "ยืนยันตัวตนกับ Facebook ไม่สำเร็จ กรุณาลองอีกครั้ง", nil)
	case errors.Is(e, f.ErrFacebookNoEmail):
		return utils.Error(c, 403, "FACEBOOK_NO_EMAIL", "ไม่ได้รับอีเมลจาก Facebook กรุณาอนุญาตให้แชร์อีเมล หรือใช้วิธีอื่น", nil)
	case errors.Is(e, f.ErrFacebookNotLinked):
		return utils.Error(c, 409, "FACEBOOK_NOT_LINKED", "อีเมลนี้มีบัญชีอยู่แล้ว กรุณาเข้าสู่ระบบด้วยวิธีเดิม", nil)
	}
	log.Printf("auth: facebook sign-in failed: %v", e)
	return studioError(c, e)
}
func (h *StudioHandler) register(c *fiber.Ctx) error { return h.auth(c, true) }
func (h *StudioHandler) login(c *fiber.Ctx) error    { return h.auth(c, false) }
func (h *StudioHandler) changePassword(c *fiber.Ctx) error {
	var r req.ChangePasswordRequest
	if parseStudio(c, &r) != nil || len([]byte(r.NewPassword)) > 72 || len([]byte(r.NewPassword)) < 10 || len([]byte(r.CurrentPassword)) > 72 || len([]byte(r.CurrentPassword)) < 10 {
		return utils.Error(c, 400, "VALIDATION_ERROR", "กรุณาใช้รหัสผ่านใหม่อย่างน้อย 10 ตัวอักษร โดยมีขนาดไม่เกิน 72 ไบต์", nil)
	}
	if r.NewPassword == r.CurrentPassword {
		return utils.Error(c, 400, "VALIDATION_ERROR", "รหัสผ่านใหม่ต้องไม่ซ้ำกับรหัสผ่านเดิม", nil)
	}
	e := h.facade.ChangePassword(c.Context(), c.Locals("userID").(string), r.CurrentPassword, r.NewPassword)
	if e != nil {
		if errors.Is(e, f.ErrUnauthorized) {
			return utils.Error(c, 401, "UNAUTHORIZED", "รหัสผ่านปัจจุบันไม่ถูกต้อง", nil)
		}
		return studioError(c, e)
	}
	// The change ended every sign-in, this one too: hand back a new one.
	d, e := h.facade.RenewSession(c.Context(), c.Locals("userID").(string))
	if e != nil {
		return studioError(c, e)
	}
	c.Set("Cache-Control", "no-store")
	return utils.Success(c, 200, d)
}
func (h *StudioHandler) me(c *fiber.Ctx) error {
	d, e := h.facade.Me(c.Context(), c.Locals("userID").(string))
	if e != nil {
		return studioError(c, e)
	}
	return utils.Success(c, 200, d)
}
func (h *StudioHandler) capabilities(c *fiber.Ctx) error {
	return utils.Success(c, 200, h.facade.Capabilities())
}
func (h *StudioHandler) image(c *fiber.Ctx) error {
	var r req.CreateImageRequest
	if parseStudio(c, &r) != nil {
		return utils.Error(c, 400, "VALIDATION_ERROR", "กรุณากรอกคำอธิบายภาพ เลือกสัดส่วนที่รองรับ และส่งรหัสคำขอให้ครบ", nil)
	}
	d, e := h.facade.CreateImage(c.Context(), c.Locals("userID").(string), r)
	if e != nil {
		return studioError(c, e)
	}
	return utils.Success(c, 201, d)
}
func (h *StudioHandler) createAsset(c *fiber.Ctx) error {
	var r req.CreateAssetRequest
	if parseStudio(c, &r) != nil {
		return utils.Error(c, 400, "VALIDATION_ERROR", "ข้อมูลชิ้นงานไม่ถูกต้อง กรุณาตรวจสอบอีกครั้ง", nil)
	}
	d, e := h.facade.CreateAsset(c.Context(), c.Locals("userID").(string), r)
	if e != nil {
		return studioError(c, e)
	}
	return utils.Success(c, 201, d)
}
func validStudioID(c *fiber.Ctx) bool { _, e := uuid.Parse(c.Params("id")); return e == nil }
func (h *StudioHandler) asset(c *fiber.Ctx) error {
	if !validStudioID(c) {
		return utils.Error(c, 400, "VALIDATION_ERROR", "รหัสชิ้นงานไม่ถูกต้อง", nil)
	}
	d, e := h.facade.GetAsset(c.Context(), c.Params("id"), c.Locals("userID").(string))
	if e != nil {
		return studioError(c, e)
	}
	return utils.Success(c, 200, d)
}
func (h *StudioHandler) listAssets(c *fiber.Ctx) error {
	if utf8.RuneCountInString(c.Query("search")) > 200 {
		return utils.Error(c, 400, "VALIDATION_ERROR", "คำค้นหายาวเกินไป กรุณาใช้ไม่เกิน 200 ตัวอักษร", nil)
	}
	page, limit := paginationParams(c)
	d, e := h.facade.ListAssets(c.Context(), c.Locals("userID").(string), c.Query("type"), strings.TrimSpace(c.Query("search")), page, limit)
	if e != nil {
		return studioError(c, e)
	}
	return utils.Success(c, 200, d)
}
func (h *StudioHandler) updateAsset(c *fiber.Ctx) error {
	if !validStudioID(c) {
		return utils.Error(c, 400, "VALIDATION_ERROR", "รหัสชิ้นงานไม่ถูกต้อง", nil)
	}
	var r req.UpdateAssetRequest
	if parseStudio(c, &r) != nil {
		return utils.Error(c, 400, "VALIDATION_ERROR", "ข้อมูลชิ้นงานไม่ถูกต้อง กรุณาตรวจสอบอีกครั้ง", nil)
	}
	d, e := h.facade.UpdateAsset(c.Context(), c.Params("id"), c.Locals("userID").(string), r)
	if e != nil {
		return studioError(c, e)
	}
	return utils.Success(c, 200, d)
}
func (h *StudioHandler) deleteAsset(c *fiber.Ctx) error {
	if !validStudioID(c) {
		return utils.Error(c, 400, "VALIDATION_ERROR", "รหัสชิ้นงานไม่ถูกต้อง", nil)
	}
	if e := h.facade.DeleteAsset(c.Context(), c.Params("id"), c.Locals("userID").(string)); e != nil {
		return studioError(c, e)
	}
	return c.SendStatus(204)
}
