package handler

import (
	"errors"
	"fmt"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

// MarketplaceHandler serves the Marketplace menu under /marketplace.
type MarketplaceHandler struct {
	facade *facade.MarketplaceFacade
	aiRate int
}

func NewMarketplaceHandler(facade *facade.MarketplaceFacade, aiRatePerMinute int) *MarketplaceHandler {
	if aiRatePerMinute < 1 {
		aiRatePerMinute = 6
	}
	return &MarketplaceHandler{facade: facade, aiRate: aiRatePerMinute}
}

// RegisterRoutes mounts on the authenticated /api/v1 router.
func (h *MarketplaceHandler) RegisterRoutes(r fiber.Router) {
	g := r.Group("/marketplace")
	// Suggestions call the text model synchronously and are free of charge, so they get their own per-user limit.
	ai := limiter.New(limiter.Config{Max: h.aiRate, Expiration: time.Minute, KeyGenerator: func(c *fiber.Ctx) string { return "marketplace-ai:" + userIDOf(c) }, LimitReached: func(c *fiber.Ctx) error {
		c.Set("Retry-After", "60")
		return utils.Error(c, fiber.StatusTooManyRequests, "RATE_LIMITED", "ขอคำแนะนำจาก AI ถี่เกินไป กรุณารอสักครู่", nil)
	}})

	g.Get("/shops", h.ListShops)
	g.Post("/shops", h.CreateShop)
	g.Get("/shops/:id", h.GetShop)
	g.Put("/shops/:id", h.UpdateShop)
	g.Delete("/shops/:id", h.DeleteShop)
	g.Post("/shops/:id/trends", ai, h.SuggestTrends)
	g.Get("/shops/:id/products", h.ListProducts)
	g.Post("/shops/:id/products", h.CreateProduct)

	g.Get("/products/:id", h.GetProduct)
	g.Put("/products/:id", h.UpdateProduct)
	g.Delete("/products/:id", h.DeleteProduct)
	g.Post("/products/:id/suggestions", ai, h.SuggestForProduct)
	g.Get("/products/:id/contents", h.ListContents)
	g.Post("/products/:id/contents", h.CreateContent)
	g.Get("/promo-options", h.PromoOptions)
	g.Post("/products/:id/promo-script", ai, h.PromoScript)
	g.Post("/products/:id/post-caption", ai, h.PostCaption)
	g.Post("/products/:id/promo-clips", h.CreatePromoClip)
	g.Post("/products/:id/promo-check", h.PromoCheck)
	g.Post("/contents/:id/finalize", h.FinalizePromoClip)
	g.Get("/products/:id/links", h.ListLinks)
	g.Post("/products/:id/links", h.CreateLink)
	g.Delete("/links/:id", h.DeleteLink)
	g.Get("/products/:id/publishes", h.ListPublishes)
	g.Post("/products/:id/publishes", h.CreatePublish)
	g.Get("/products/:id/sales", h.GetSales)
	g.Post("/products/:id/sales", h.UpsertSales)

	g.Delete("/contents/:id", h.DeleteContent)
	g.Delete("/publishes/:id", h.DeletePublish)
	g.Delete("/sales/:id", h.DeleteSale)
}

func marketplaceError(c *fiber.Ctx, err error) error {
	if r, ok := insufficientPoints(c, err); ok {
		return r
	}
	var rule *facade.MarketplaceRuleError
	if errors.As(err, &rule) {
		return utils.Error(c, fiber.StatusUnprocessableEntity, "RULE_MUST", "บทมีคำที่เสี่ยงผิดกฎโฆษณา กรุณาแก้ตามที่ระบบแนะนำก่อนสร้างคลิป", rule.Hits)
	}
	var long *facade.MarketplaceVoiceLengthError
	if errors.As(err, &long) {
		msg := fmt.Sprintf("บทพากย์พูดจริงยาว %.1f วินาที แต่คลิป %d วินาทีพูดได้ไม่เกิน %.1f วินาที ตัดบทให้สั้นลงหรือเพิ่มความยาวคลิป (คืนพอยต์เสียงแล้ว)", long.Seconds, long.Clip, long.Limit)
		return utils.Error(c, fiber.StatusUnprocessableEntity, "VOICE_TOO_LONG", msg, fiber.Map{"seconds": long.Seconds, "limit": long.Limit})
	}
	switch {
	case errors.Is(err, facade.ErrMarketplaceLimit):
		return utils.Error(c, fiber.StatusConflict, "MARKETPLACE_LIMIT_REACHED", "จำนวนรายการครบขีดจำกัดแล้ว กรุณาลบรายการที่ไม่ใช้ก่อน", nil)
	case errors.Is(err, facade.ErrMarketplaceAIUnavailable):
		return utils.Error(c, fiber.StatusServiceUnavailable, "AI_NOT_CONFIGURED", "ระบบยังไม่ได้ตั้งค่าโมเดลสำหรับคำแนะนำ AI กรุณาติดต่อผู้ดูแลระบบ", nil)
	case errors.Is(err, facade.ErrMarketplaceAIFailed):
		return utils.Error(c, fiber.StatusBadGateway, "AI_FAILED", "AI สร้างคำแนะนำไม่สำเร็จ กรุณาลองใหม่อีกครั้ง", nil)
	case errors.Is(err, facade.ErrMarketplacePromoUnavailable):
		return utils.Error(c, fiber.StatusServiceUnavailable, "VIDEO_UNAVAILABLE", "ระบบสร้างวิดีโอยังไม่พร้อมใช้งาน กรุณาติดต่อผู้ดูแลระบบ", nil)
	case errors.Is(err, facade.ErrRateLimit):
		return utils.Error(c, fiber.StatusTooManyRequests, "RATE_LIMITED", "มีวิดีโอที่กำลังสร้างอยู่มากเกินไป กรุณารอให้งานก่อนหน้าเสร็จก่อน", nil)
	case errors.Is(err, facade.ErrModelInvalid):
		return utils.Error(c, fiber.StatusUnprocessableEntity, "MODEL_NOT_SUPPORTED", "โมเดลวิดีโอไม่รองรับสัดส่วนหรือความยาวที่เลือก กรุณาปรับแล้วลองใหม่", nil)
	case errors.Is(err, facade.ErrDraftExpired):
		return utils.Error(c, fiber.StatusConflict, "DRAFT_EXPIRED", "ร่างคลิปนี้หมดอายุแล้ว กรุณาสร้างคลิปใหม่", nil)
	case errors.Is(err, facade.ErrConflict):
		return utils.Error(c, fiber.StatusConflict, "CONFLICT", "คลิปนี้ยังทำเป็นวิดีโอจริงไม่ได้ (ต้องเป็นร่างที่สร้างเสร็จแล้ว)", nil)
	case errors.Is(err, facade.ErrInvalidFileType):
		return utils.Error(c, fiber.StatusBadRequest, "INVALID_FILE_TYPE", "ไฟล์ที่แนบต้องเป็นรูปภาพ", nil)
	case errors.Is(err, facade.ErrMarketplaceVoiceRequired):
		return utils.Error(c, fiber.StatusUnprocessableEntity, "VOICE_REQUIRED", "เลือกเสียงพากย์ก่อนใส่บทพากย์ หรือเว้นบทพากย์ว่างไว้ถ้าต้องการแค่เพลง", nil)
	case errors.Is(err, facade.ErrVoiceRejected):
		return utils.Error(c, fiber.StatusUnprocessableEntity, "VOICE_REJECTED", "ระบบเสียงไม่รับบทพากย์หรือเสียงนี้ กรุณาปรับบทพากย์หรือเปลี่ยนเสียง", nil)
	case errors.Is(err, facade.ErrVoiceUnavailable), errors.Is(err, facade.ErrVoiceNotGranted):
		return utils.Error(c, fiber.StatusServiceUnavailable, "VOICE_UNAVAILABLE", "ระบบเสียงพากย์ยังไม่พร้อมใช้งาน กรุณาลองใหม่ภายหลัง", nil)
	case errors.Is(err, facade.ErrVoiceFailed):
		return utils.Error(c, fiber.StatusBadGateway, "VOICE_FAILED", "สร้างเสียงพากย์ไม่สำเร็จ กรุณาลองใหม่ (คืนพอยต์เสียงแล้ว)", nil)
	}
	return mapFacadeError(c, err)
}

// marketplaceBody parses and validates a JSON body; ok is false when a response was already sent.
func marketplaceBody(c *fiber.Ctx, req any) (ok bool, sent error) {
	if err := c.BodyParser(req); err != nil {
		return false, utils.Error(c, fiber.StatusBadRequest, "VALIDATION_ERROR", "invalid request body", nil)
	}
	if errs := validateRequest(req); errs != nil {
		return false, utils.Error(c, fiber.StatusBadRequest, "VALIDATION_ERROR", "validation failed", errs)
	}
	return true, nil
}

func marketplaceQuery(c *fiber.Ctx) (facade.MarketplaceListQuery, []fieldError) {
	var q requests.MarketplaceListQuery
	if err := c.QueryParser(&q); err != nil {
		return facade.MarketplaceListQuery{}, []fieldError{{Field: "query", Message: "is invalid"}}
	}
	if errs := validateRequest(q); errs != nil {
		return facade.MarketplaceListQuery{}, errs
	}
	page, limit := paginationParams(c)
	return facade.MarketplaceListQuery{Query: q.Q, Status: q.Status, Page: page, Limit: limit}, nil
}

// ── Shops ─────────────────────────────────────────────────────────────────────

func (h *MarketplaceHandler) ListShops(c *fiber.Ctx) error {
	q, errs := marketplaceQuery(c)
	if errs != nil {
		return utils.Error(c, fiber.StatusBadRequest, "VALIDATION_ERROR", "validation failed", errs)
	}
	list, err := h.facade.ListShops(c.Context(), userIDOf(c), q)
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, list)
}

func shopInput(req requests.MarketplaceShopRequest) facade.MarketplaceShopInput {
	return facade.MarketplaceShopInput{
		Name: req.Name, Description: req.Description, Category: req.Category, LogoUploadID: req.LogoUploadID,
		Phone: req.Phone, Email: req.Email, LineID: req.LineID, Website: req.Website, Address: req.Address,
		BrandTone: req.BrandTone, TargetAudience: req.TargetAudience,
		TiktokShopURL: req.TiktokShopURL, ShopeeURL: req.ShopeeURL, LazadaURL: req.LazadaURL, Status: req.Status,
		Kind: req.Kind,
	}
}

func (h *MarketplaceHandler) CreateShop(c *fiber.Ctx) error {
	var req requests.MarketplaceShopRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	dto, err := h.facade.CreateShop(c.Context(), userIDOf(c), shopInput(req))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusCreated, dto)
}

func (h *MarketplaceHandler) GetShop(c *fiber.Ctx) error {
	dto, err := h.facade.GetShop(c.Context(), c.Params("id"), userIDOf(c))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto)
}

func (h *MarketplaceHandler) UpdateShop(c *fiber.Ctx) error {
	var req requests.MarketplaceShopRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	dto, err := h.facade.UpdateShop(c.Context(), c.Params("id"), userIDOf(c), shopInput(req))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto)
}

func (h *MarketplaceHandler) DeleteShop(c *fiber.Ctx) error {
	if err := h.facade.DeleteShop(c.Context(), c.Params("id"), userIDOf(c)); err != nil {
		return marketplaceError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *MarketplaceHandler) SuggestTrends(c *fiber.Ctx) error {
	dto, err := h.facade.SuggestTrends(c.Context(), c.Params("id"), userIDOf(c))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto)
}

// ── Products ──────────────────────────────────────────────────────────────────

func (h *MarketplaceHandler) ListProducts(c *fiber.Ctx) error {
	q, errs := marketplaceQuery(c)
	if errs != nil {
		return utils.Error(c, fiber.StatusBadRequest, "VALIDATION_ERROR", "validation failed", errs)
	}
	list, err := h.facade.ListProducts(c.Context(), c.Params("id"), userIDOf(c), q)
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, list)
}

func productInput(req requests.MarketplaceProductRequest) facade.MarketplaceProductInput {
	return facade.MarketplaceProductInput{
		Name: req.Name, Description: req.Description, SellingPoints: req.SellingPoints, Category: req.Category, SKU: req.SKU,
		Price: req.Price, Stock: req.Stock, Status: req.Status, ImageUploadIDs: req.ImageUploadIDs,
		TiktokShopURL: req.TiktokShopURL, ShopeeURL: req.ShopeeURL, LazadaURL: req.LazadaURL,
		AffiliatePlatform: req.AffiliatePlatform, ProductURL: req.ProductURL, SourceShop: req.SourceShop, TermsNote: req.TermsNote,
		CommissionRate: req.CommissionRate, AffiliateURL: req.AffiliateURL, AffiliateLinkLabel: req.AffiliateLinkLabel,
	}
}

func (h *MarketplaceHandler) CreateProduct(c *fiber.Ctx) error {
	var req requests.MarketplaceProductRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	dto, err := h.facade.CreateProduct(c.Context(), c.Params("id"), userIDOf(c), productInput(req))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusCreated, dto)
}

func (h *MarketplaceHandler) GetProduct(c *fiber.Ctx) error {
	dto, err := h.facade.GetProduct(c.Context(), c.Params("id"), userIDOf(c))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto)
}

func (h *MarketplaceHandler) UpdateProduct(c *fiber.Ctx) error {
	var req requests.MarketplaceProductRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	dto, err := h.facade.UpdateProduct(c.Context(), c.Params("id"), userIDOf(c), productInput(req))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto)
}

func (h *MarketplaceHandler) DeleteProduct(c *fiber.Ctx) error {
	if err := h.facade.DeleteProduct(c.Context(), c.Params("id"), userIDOf(c)); err != nil {
		return marketplaceError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *MarketplaceHandler) SuggestForProduct(c *fiber.Ctx) error {
	dto, err := h.facade.SuggestForProduct(c.Context(), c.Params("id"), userIDOf(c))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto)
}

// ── Contents ──────────────────────────────────────────────────────────────────

func (h *MarketplaceHandler) ListContents(c *fiber.Ctx) error {
	items, err := h.facade.ListContents(c.Context(), c.Params("id"), userIDOf(c))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto.MarketplaceContentListDTO{Items: items})
}

func (h *MarketplaceHandler) CreateContent(c *fiber.Ctx) error {
	var req requests.MarketplaceContentRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	dto, err := h.facade.CreateContent(c.Context(), c.Params("id"), userIDOf(c), facade.MarketplaceContentInput{
		Kind: req.Kind, Title: req.Title, Brief: req.Brief, RefType: req.RefType, RefID: req.RefID,
	})
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusCreated, dto)
}

func (h *MarketplaceHandler) PromoOptions(c *fiber.Ctx) error {
	return utils.Success(c, fiber.StatusOK, h.facade.PromoOptions())
}

func (h *MarketplaceHandler) PromoScript(c *fiber.Ctx) error {
	var req requests.MarketplacePromoScriptRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	out, err := h.facade.PromoScript(c.Context(), c.Params("id"), userIDOf(c), facade.MarketplacePromoScriptInput{Style: req.Style, DurationSeconds: req.DurationSeconds})
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *MarketplaceHandler) ListLinks(c *fiber.Ctx) error {
	items, err := h.facade.ListLinks(c.Context(), c.Params("id"), userIDOf(c))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, fiber.Map{"items": items})
}

func (h *MarketplaceHandler) CreateLink(c *fiber.Ctx) error {
	var req requests.MarketplaceLinkRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	out, err := h.facade.CreateLink(c.Context(), c.Params("id"), userIDOf(c), facade.MarketplaceLinkInput{Platform: req.Platform, URL: req.URL, Label: req.Label})
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusCreated, out)
}

func (h *MarketplaceHandler) DeleteLink(c *fiber.Ctx) error {
	if err := h.facade.DeleteLink(c.Context(), c.Params("id"), userIDOf(c)); err != nil {
		return marketplaceError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *MarketplaceHandler) PostCaption(c *fiber.Ctx) error {
	var req requests.MarketplacePostCaptionRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	out, err := h.facade.PostCaption(c.Context(), c.Params("id"), userIDOf(c), facade.MarketplaceCaptionInput{Platform: req.Platform, ContentID: req.ContentID})
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *MarketplaceHandler) PromoCheck(c *fiber.Ctx) error {
	var req requests.MarketplacePromoCheckRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	out, err := h.facade.PromoCheck(c.Context(), c.Params("id"), userIDOf(c), facade.MarketplacePromoCheckInput{Scene: req.Scene, Voiceover: req.Voiceover, Speaker: req.Speaker, Actor: req.Actor, ActorDescription: req.ActorDescription, Voice: req.Voice})
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *MarketplaceHandler) CreatePromoClip(c *fiber.Ctx) error {
	var req requests.MarketplacePromoClipRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	out, err := h.facade.CreatePromoClip(c.Context(), c.Params("id"), userIDOf(c), facade.MarketplacePromoClipInput{
		Title: req.Title, Style: req.Style, Scene: req.Scene, Voiceover: req.Voiceover, Actor: req.Actor, ActorDescription: req.ActorDescription, Speaker: req.Speaker, Voice: req.Voice,
		ImageIDs: req.ImageIDs, UploadIDs: req.UploadIDs,
		AspectRatio: req.AspectRatio, DurationSeconds: req.DurationSeconds, Draft: req.Draft, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusCreated, out)
}

func (h *MarketplaceHandler) FinalizePromoClip(c *fiber.Ctx) error {
	var req requests.MarketplaceFinalizeClipRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	out, err := h.facade.FinalizePromoClip(c.Context(), c.Params("id"), userIDOf(c), req.IdempotencyKey)
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, out)
}

func (h *MarketplaceHandler) DeleteContent(c *fiber.Ctx) error {
	if err := h.facade.DeleteContent(c.Context(), c.Params("id"), userIDOf(c)); err != nil {
		return marketplaceError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// ── Publishes ─────────────────────────────────────────────────────────────────

func (h *MarketplaceHandler) ListPublishes(c *fiber.Ctx) error {
	items, err := h.facade.ListPublishes(c.Context(), c.Params("id"), userIDOf(c))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto.MarketplacePublishListDTO{Items: items})
}

func (h *MarketplaceHandler) CreatePublish(c *fiber.Ctx) error {
	var req requests.MarketplacePublishRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	dto, err := h.facade.CreatePublish(c.Context(), c.Params("id"), userIDOf(c), facade.MarketplacePublishInput{
		ContentID: req.ContentID, Platform: req.Platform, Caption: req.Caption, PostURL: req.PostURL, PostedOn: req.PostedOn, LinkID: req.LinkID,
	})
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusCreated, dto)
}

func (h *MarketplaceHandler) DeletePublish(c *fiber.Ctx) error {
	if err := h.facade.DeletePublish(c.Context(), c.Params("id"), userIDOf(c)); err != nil {
		return marketplaceError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// ── Sales ─────────────────────────────────────────────────────────────────────

func (h *MarketplaceHandler) GetSales(c *fiber.Ctx) error {
	dto, err := h.facade.GetSales(c.Context(), c.Params("id"), userIDOf(c), c.QueryInt("days", 30))
	if err != nil {
		return marketplaceError(c, err)
	}
	return utils.Success(c, fiber.StatusOK, dto)
}

func (h *MarketplaceHandler) UpsertSales(c *fiber.Ctx) error {
	var req requests.MarketplaceSalesRequest
	if ok, sent := marketplaceBody(c, &req); !ok {
		return sent
	}
	rows := make([]facade.MarketplaceSaleInput, 0, len(req.Rows))
	for _, r := range req.Rows {
		rows = append(rows, facade.MarketplaceSaleInput{Platform: r.Platform, Date: r.Date, Units: r.Units, Orders: r.Orders, Revenue: r.Revenue})
	}
	if err := h.facade.UpsertSales(c.Context(), c.Params("id"), userIDOf(c), rows); err != nil {
		return marketplaceError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *MarketplaceHandler) DeleteSale(c *fiber.Ctx) error {
	if err := h.facade.DeleteSale(c.Context(), c.Params("id"), userIDOf(c)); err != nil {
		return marketplaceError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
