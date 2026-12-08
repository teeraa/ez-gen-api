package handler

import (
	"errors"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
)

// TikTokHandler connects a TikTok account and sends promo clips to it (under /marketplace).
type TikTokHandler struct{ facade *facade.TikTokFacade }

func NewTikTokHandler(f *facade.TikTokFacade) *TikTokHandler { return &TikTokHandler{facade: f} }

// RegisterRoutes mounts on the authenticated /api/v1 router.
func (h *TikTokHandler) RegisterRoutes(r fiber.Router) {
	g := r.Group("/marketplace")
	g.Get("/tiktok/account", h.Account)
	g.Delete("/tiktok/account", h.Disconnect)
	g.Post("/tiktok/connect", h.Connect)
	g.Post("/tiktok/callback", h.Callback)
	g.Get("/tiktok/creator", h.Creator)
	g.Get("/tiktok/posts/:id", h.Post)
	g.Get("/contents/:id/tiktok", h.Posts)
	g.Post("/contents/:id/tiktok", h.Send)
}

func tiktokError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, facade.ErrTikTokUnavailable):
		return utils.Error(c, fiber.StatusServiceUnavailable, "TIKTOK_UNAVAILABLE", "ระบบยังไม่ได้ตั้งค่าการเชื่อมต่อ TikTok กรุณาติดต่อผู้ดูแลระบบ", nil)
	case errors.Is(err, facade.ErrTikTokNotConnected):
		return utils.Error(c, fiber.StatusConflict, "TIKTOK_NOT_CONNECTED", "ยังไม่ได้เชื่อมต่อบัญชี TikTok", nil)
	case errors.Is(err, facade.ErrTikTokState):
		return utils.Error(c, fiber.StatusBadRequest, "TIKTOK_STATE_INVALID", "ลิงก์เชื่อมต่อหมดอายุหรือไม่ใช่ของบัญชีนี้ กรุณากดเชื่อมต่อใหม่", nil)
	case errors.Is(err, facade.ErrTikTokReconnect):
		return utils.Error(c, fiber.StatusConflict, "TIKTOK_RECONNECT", "สิทธิ์เข้าถึง TikTok หมดอายุแล้ว กรุณาเชื่อมต่อบัญชีใหม่", nil)
	case errors.Is(err, facade.ErrTikTokScope):
		return utils.Error(c, fiber.StatusConflict, "TIKTOK_SCOPE_MISSING", "บัญชี TikTok ไม่ได้อนุญาตให้ส่งวิดีโอ กรุณาเชื่อมต่อใหม่และเปิดสิทธิ์อัปโหลด", nil)
	case errors.Is(err, facade.ErrTikTokClipNotReady):
		return utils.Error(c, fiber.StatusConflict, "CLIP_NOT_READY", "คลิปนี้ยังสร้างไม่เสร็จ รอให้เสร็จก่อนส่งเข้า TikTok", nil)
	case errors.Is(err, facade.ErrTikTokBusy):
		return utils.Error(c, fiber.StatusConflict, "TIKTOK_BUSY", "คลิปนี้กำลังส่งเข้า TikTok อยู่ รอให้เสร็จก่อน", nil)
	case errors.Is(err, facade.ErrTikTokPublishScope):
		return utils.Error(c, fiber.StatusConflict, "TIKTOK_PUBLISH_SCOPE_MISSING", "บัญชี TikTok ยังไม่ได้อนุญาตให้โพสต์ตรง กรุณาเชื่อมต่อใหม่และเปิดสิทธิ์โพสต์", nil)
	case errors.Is(err, facade.ErrTikTokPostCap):
		return utils.Error(c, fiber.StatusConflict, "TIKTOK_POST_LIMIT", "TikTok แจ้งว่าบัญชีนี้โพสต์เพิ่มตอนนี้ไม่ได้ กรุณาลองใหม่ภายหลัง", nil)
	case errors.Is(err, facade.ErrTikTokPrivacy):
		return utils.Error(c, fiber.StatusUnprocessableEntity, "TIKTOK_PRIVACY_INVALID", "เลือกผู้ที่ดูโพสต์ได้จากตัวเลือกที่ TikTok ให้มา", nil)
	case errors.Is(err, facade.ErrTikTokBrandPrivate):
		return utils.Error(c, fiber.StatusUnprocessableEntity, "TIKTOK_BRANDED_PRIVATE", "เนื้อหาแบรนด์ตั้งเป็น “เฉพาะฉัน” ไม่ได้", nil)
	case errors.Is(err, facade.ErrTikTokTooLong):
		return utils.Error(c, fiber.StatusUnprocessableEntity, "TIKTOK_VIDEO_TOO_LONG", "คลิปยาวเกินกว่าที่บัญชี TikTok นี้โพสต์ได้", nil)
	case errors.Is(err, facade.ErrTikTokTitle):
		return utils.Error(c, fiber.StatusUnprocessableEntity, "TIKTOK_TITLE_TOO_LONG", "แคปชันยาวเกิน 2,200 ตัวอักษร", nil)
	case errors.Is(err, facade.ErrTikTokFailed):
		return utils.Error(c, fiber.StatusBadGateway, "TIKTOK_FAILED", "TikTok ไม่ตอบรับคำขอ กรุณาลองใหม่อีกครั้ง", nil)
	}
	return mapFacadeError(c, err)
}

func (h *TikTokHandler) Account(c *fiber.Ctx) error {
	out, err := h.facade.Account(c.UserContext(), userIDOf(c))
	if err != nil {
		return tiktokError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *TikTokHandler) Connect(c *fiber.Ctx) error {
	out, err := h.facade.ConnectURL(c.UserContext(), userIDOf(c))
	if err != nil {
		return tiktokError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *TikTokHandler) Callback(c *fiber.Ctx) error {
	var req requests.TikTokCallbackRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	out, err := h.facade.Callback(c.UserContext(), userIDOf(c), req.Code, req.State)
	if err != nil {
		return tiktokError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *TikTokHandler) Disconnect(c *fiber.Ctx) error {
	if err := h.facade.Disconnect(c.UserContext(), userIDOf(c)); err != nil {
		return tiktokError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *TikTokHandler) Creator(c *fiber.Ctx) error {
	out, err := h.facade.Creator(c.UserContext(), userIDOf(c))
	if err != nil {
		return tiktokError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *TikTokHandler) Send(c *fiber.Ctx) error {
	var req requests.TikTokSendRequest
	if len(c.Body()) > 0 {
		if ok, sent := marketplaceBody(c, &req); !ok {
			return sent
		}
	}
	var out *dto.TikTokPostDTO
	var err error
	if req.Mode == "direct" {
		if req.PrivacyLevel == "" {
			return utils.Error(c, fiber.StatusBadRequest, "VALIDATION_ERROR", "privacyLevel is required for a direct post", nil)
		}
		out, err = h.facade.SendDirect(c.UserContext(), userIDOf(c), c.Params("id"), facade.TikTokDirectInput{
			Title: req.Title, PrivacyLevel: req.PrivacyLevel, AllowComment: req.AllowComment, AllowDuet: req.AllowDuet,
			AllowStitch: req.AllowStitch, BrandOrganic: req.BrandOrganic, BrandContent: req.BrandContent})
	} else {
		out, err = h.facade.SendDraft(c.UserContext(), userIDOf(c), c.Params("id"))
	}
	if err != nil {
		return tiktokError(c, err)
	}
	return utils.Success(c, fiber.StatusAccepted, out)
}

func (h *TikTokHandler) Posts(c *fiber.Ctx) error {
	out, err := h.facade.Posts(c.UserContext(), userIDOf(c), c.Params("id"))
	if err != nil {
		return tiktokError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *TikTokHandler) Post(c *fiber.Ctx) error {
	out, err := h.facade.Post(c.UserContext(), userIDOf(c), c.Params("id"))
	if err != nil {
		return tiktokError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}
