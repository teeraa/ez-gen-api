package handler

import (
	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
)

// ShowcaseHandler serves curated videos for the public landing page.
type ShowcaseHandler struct {
	facade facade.ShowcaseFacade
}

func NewShowcaseHandler(facade facade.ShowcaseFacade) *ShowcaseHandler {
	return &ShowcaseHandler{facade: facade}
}

// RegisterPublicRoutes mounts unauthenticated routes on the /api/v1/public router.
func (h *ShowcaseHandler) RegisterPublicRoutes(r fiber.Router) {
	r.Get("/showcase", h.List)
}

func (h *ShowcaseHandler) List(c *fiber.Ctx) error {
	items, err := h.facade.List(c.Context())
	if err != nil {
		return mapFacadeError(c, err)
	}
	c.Set(fiber.HeaderCacheControl, "public, max-age=300")
	return utils.Success(c, fiber.StatusOK, fiber.Map{"items": items})
}
