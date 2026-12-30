package handler

import (
	"errors"
	"log"

	f "github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
)

// OverviewHandler serves the dashboard (/overview) and the cross-menu work library (/overview/library).
type OverviewHandler struct{ facade *f.OverviewFacade }

func NewOverviewHandler(facade *f.OverviewFacade) *OverviewHandler {
	return &OverviewHandler{facade: facade}
}

// RegisterRoutes mounts on the authenticated /api/v1 router.
func (h *OverviewHandler) RegisterRoutes(r fiber.Router) {
	r.Get("/overview", h.dashboard)
	r.Get("/overview/summary", h.summary)
	r.Get("/overview/videos", h.videos)
	r.Get("/overview/points", h.points)
	r.Get("/overview/failed", h.failed)
	r.Get("/overview/jobs", h.jobs)
	r.Get("/overview/library", h.library)
}

func overviewError(c *fiber.Ctx, e error) error {
	if errors.Is(e, f.ErrValidation) {
		return utils.Error(c, fiber.StatusUnprocessableEntity, "VALIDATION_ERROR", "ข้อมูลไม่ถูกต้อง", nil)
	}
	log.Printf("[overview] %v", e)
	return utils.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", "โหลดข้อมูลไม่สำเร็จ กรุณาลองใหม่", nil)
}

func (h *OverviewHandler) dashboard(c *fiber.Ctx) error {
	v, e := h.facade.Dashboard(c.Context(), productionUser(c))
	if e != nil {
		return overviewError(c, e)
	}
	c.Set("Cache-Control", "private, no-cache")
	return utils.Success(c, fiber.StatusOK, v)
}

func (h *OverviewHandler) summary(c *fiber.Ctx) error {
	v, e := h.facade.Summary(c.Context(), productionUser(c))
	if e != nil {
		return overviewError(c, e)
	}
	c.Set("Cache-Control", "private, no-cache")
	return utils.Success(c, fiber.StatusOK, v)
}

func (h *OverviewHandler) videos(c *fiber.Ctx) error {
	v, e := h.facade.Videos(c.Context(), productionUser(c), c.QueryInt("limit", 9))
	if e != nil {
		return overviewError(c, e)
	}
	c.Set("Cache-Control", "private, no-cache")
	return utils.Success(c, fiber.StatusOK, v)
}

func (h *OverviewHandler) points(c *fiber.Ctx) error {
	v, e := h.facade.PointUsage(c.Context(), productionUser(c), c.Query("range"))
	if e != nil {
		return overviewError(c, e)
	}
	c.Set("Cache-Control", "private, no-cache")
	return utils.Success(c, fiber.StatusOK, v)
}

func (h *OverviewHandler) failed(c *fiber.Ctx) error {
	v, e := h.facade.Failed(c.Context(), productionUser(c), c.QueryInt("limit", 50))
	if e != nil {
		return overviewError(c, e)
	}
	c.Set("Cache-Control", "private, no-cache")
	return utils.Success(c, fiber.StatusOK, v)
}

func (h *OverviewHandler) jobs(c *fiber.Ctx) error {
	v, e := h.facade.Jobs(c.Context(), productionUser(c))
	if e != nil {
		return overviewError(c, e)
	}
	c.Set("Cache-Control", "private, no-cache")
	return utils.Success(c, fiber.StatusOK, v)
}

func (h *OverviewHandler) library(c *fiber.Ctx) error {
	v, e := h.facade.Library(c.Context(), productionUser(c), c.Query("kind"), c.Query("q"), c.QueryInt("page", 1), c.QueryInt("limit", 20))
	if e != nil {
		return overviewError(c, e)
	}
	c.Set("Cache-Control", "private, no-cache")
	return utils.Success(c, fiber.StatusOK, v)
}
