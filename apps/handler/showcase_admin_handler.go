package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strconv"

	"github.com/ez-gen/ez-gen-api/apps/facade"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
)

// ShowcaseAdminHandler serves the admin menu that curates the landing page (/api/v1/admin/showcase).
// It also serves the art-style pictures of the series style picker (/api/v1/admin/style-samples).
type ShowcaseAdminHandler struct {
	facade *facade.ShowcaseAdminFacade
	styles *facade.StyleSampleFacade
}

func NewShowcaseAdminHandler(f *facade.ShowcaseAdminFacade, styles *facade.StyleSampleFacade) *ShowcaseAdminHandler {
	return &ShowcaseAdminHandler{facade: f, styles: styles}
}

func (h *ShowcaseAdminHandler) RegisterRoutes(r fiber.Router) {
	admin := func(c *fiber.Ctx) error {
		user, _ := c.Locals("userID").(string)
		if err := h.facade.RequireAdmin(c.Context(), user); err != nil {
			return showcaseAdminError(c, err)
		}
		return c.Next()
	}
	h.registerStyleSamples(r.Group("/admin/style-samples", admin))
	g := r.Group("/admin/showcase", admin)
	g.Get("/", func(c *fiber.Ctx) error {
		out, err := h.facade.List(c.Context())
		return showcaseAdminRespond(c, fiber.StatusOK, out, err)
	})
	g.Get("/sources", func(c *fiber.Ctx) error {
		page, _ := strconv.Atoi(c.Query("page", "1"))
		limit, _ := strconv.Atoi(c.Query("limit", "24"))
		out, err := h.facade.Sources(c.Context(), c.Locals("userID").(string), c.Query("kind"), c.Query("q"), page, limit)
		return showcaseAdminRespond(c, fiber.StatusOK, out, err)
	})
	g.Post("/", func(c *fiber.Ctx) error {
		var in req.ShowcaseAddRequest
		if err := showcaseAdminBody(c, &in); err != nil {
			return showcaseAdminError(c, err)
		}
		out, err := h.facade.Add(c.Context(), c.Locals("userID").(string), in)
		return showcaseAdminRespond(c, fiber.StatusCreated, out, err)
	})
	g.Post("/upload", func(c *fiber.Ctx) error {
		file, err := c.FormFile("file")
		if err != nil {
			return showcaseAdminError(c, &facade.ShowcaseAdminError{Status: 422, Code: "VALIDATION_ERROR", Message: "กรุณาเลือกไฟล์"})
		}
		if file.Size > facade.ShowcaseUploadMaxBytes {
			return utils.Error(c, fiber.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "ไฟล์ใหญ่เกิน 50 MB", nil)
		}
		reader, err := file.Open()
		if err != nil {
			return showcaseAdminError(c, &facade.ShowcaseAdminError{Status: 422, Code: "VALIDATION_ERROR", Message: "อ่านไฟล์ไม่ได้"})
		}
		defer reader.Close()
		data, err := io.ReadAll(io.LimitReader(reader, facade.ShowcaseUploadMaxBytes+1))
		if err != nil {
			return showcaseAdminError(c, &facade.ShowcaseAdminError{Status: 422, Code: "VALIDATION_ERROR", Message: "อ่านไฟล์ไม่ได้"})
		}
		var subtitle *string
		if s := c.FormValue("subtitle"); s != "" {
			subtitle = &s
		}
		seconds, _ := strconv.Atoi(c.FormValue("duration"))
		out, err := h.facade.Upload(c.Context(), c.Locals("userID").(string), c.FormValue("slot"), c.FormValue("title"), subtitle, c.FormValue("aspectRatio"), seconds, data)
		return showcaseAdminRespond(c, fiber.StatusCreated, out, err)
	})
	g.Put("/order", func(c *fiber.Ctx) error {
		var in req.ShowcaseReorderRequest
		if err := showcaseAdminBody(c, &in); err != nil {
			return showcaseAdminError(c, err)
		}
		out, err := h.facade.Reorder(c.Context(), in)
		return showcaseAdminRespond(c, fiber.StatusOK, out, err)
	})
	g.Patch("/:id", func(c *fiber.Ctx) error {
		var in req.ShowcaseUpdateRequest
		if err := showcaseAdminBody(c, &in); err != nil {
			return showcaseAdminError(c, err)
		}
		out, err := h.facade.Update(c.Context(), c.Params("id"), in)
		return showcaseAdminRespond(c, fiber.StatusOK, out, err)
	})
	g.Delete("/:id", func(c *fiber.Ctx) error {
		if err := h.facade.Delete(c.Context(), c.Params("id")); err != nil {
			return showcaseAdminError(c, err)
		}
		return utils.Success(c, fiber.StatusOK, fiber.Map{"deleted": true})
	})
}

func showcaseAdminBody(c *fiber.Ctx, out any) error {
	d := json.NewDecoder(bytes.NewReader(c.Body()))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return &facade.ShowcaseAdminError{Status: 422, Code: "VALIDATION_ERROR", Message: "รูปแบบข้อมูลไม่ถูกต้อง"}
	}
	return nil
}

func showcaseAdminRespond(c *fiber.Ctx, status int, out any, err error) error {
	if err != nil {
		return showcaseAdminError(c, err)
	}
	return utils.Success(c, status, out)
}

func showcaseAdminError(c *fiber.Ctx, err error) error {
	var known *facade.ShowcaseAdminError
	if errors.As(err, &known) {
		return utils.Error(c, known.Status, known.Code, known.Message, nil)
	}
	log.Printf("[showcase-admin] %s %s: %v", c.Method(), c.Path(), err)
	return utils.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", "เกิดข้อผิดพลาด กรุณาลองใหม่", nil)
}

func (h *ShowcaseAdminHandler) registerStyleSamples(g fiber.Router) {
	g.Get("/", func(c *fiber.Ctx) error {
		out, err := h.styles.List(c.Context())
		return showcaseAdminRespond(c, fiber.StatusOK, out, err)
	})
	g.Post("/:style/generate", func(c *fiber.Ctx) error {
		var in struct {
			Scene string `json:"scene"`
		}
		if len(c.Body()) > 0 {
			if err := showcaseAdminBody(c, &in); err != nil {
				return showcaseAdminError(c, err)
			}
		}
		out, err := h.styles.Generate(c.Context(), c.Locals("userID").(string), c.Params("style"), in.Scene)
		return showcaseAdminRespond(c, fiber.StatusOK, out, err)
	})
	g.Post("/:style/upload", func(c *fiber.Ctx) error {
		file, err := c.FormFile("file")
		if err != nil {
			return showcaseAdminError(c, &facade.ShowcaseAdminError{Status: 422, Code: "VALIDATION_ERROR", Message: "กรุณาเลือกไฟล์ภาพ"})
		}
		if file.Size > facade.StyleSampleUploadMaxBytes {
			return utils.Error(c, fiber.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "ไฟล์ใหญ่เกิน 15 MB", nil)
		}
		reader, err := file.Open()
		if err != nil {
			return showcaseAdminError(c, &facade.ShowcaseAdminError{Status: 422, Code: "VALIDATION_ERROR", Message: "อ่านไฟล์ไม่ได้"})
		}
		defer reader.Close()
		data, err := io.ReadAll(io.LimitReader(reader, facade.StyleSampleUploadMaxBytes+1))
		if err != nil {
			return showcaseAdminError(c, &facade.ShowcaseAdminError{Status: 422, Code: "VALIDATION_ERROR", Message: "อ่านไฟล์ไม่ได้"})
		}
		out, err := h.styles.Upload(c.Context(), c.Locals("userID").(string), c.Params("style"), data)
		return showcaseAdminRespond(c, fiber.StatusOK, out, err)
	})
	g.Delete("/:style", func(c *fiber.Ctx) error {
		if err := h.styles.Reset(c.Context(), c.Params("style")); err != nil {
			return showcaseAdminError(c, err)
		}
		return utils.Success(c, fiber.StatusOK, fiber.Map{"reset": true})
	})
}
