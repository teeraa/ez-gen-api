package handler

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	f "github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
)

// UserEventsHandler serves GET /events, the server-sent events every studio page listens to.
type UserEventsHandler struct{ events *f.UserEvents }

func NewUserEventsHandler(events *f.UserEvents) *UserEventsHandler {
	return &UserEventsHandler{events: events}
}

// RegisterRoutes mounts on the authenticated /api/v1 router.
func (h *UserEventsHandler) RegisterRoutes(r fiber.Router) { r.Get("/events", h.stream) }

func (h *UserEventsHandler) stream(c *fiber.Ctx) error {
	// Cloned: the stream outlives the request that Fiber's strings point into.
	s, e := h.events.Watch(c.Context(), strings.Clone(productionUser(c)))
	if errors.Is(e, f.ErrUserEventsLimit) {
		return utils.Error(c, fiber.StatusTooManyRequests, "TOO_MANY_STREAMS", "เปิดหลายหน้าพร้อมกันเกินไป", nil)
	}
	if e != nil {
		log.Printf("[events] watch: %v", e)
		return utils.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", "เชื่อมต่อการแจ้งเตือนไม่สำเร็จ", nil)
	}
	seen := strings.Clone(c.Get("Last-Event-ID"))
	c.Set("Content-Type", "text/event-stream; charset=utf-8")
	c.Set("Cache-Control", "no-cache")
	c.Set("X-Accel-Buffering", "no")
	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		fmt.Fprint(w, "retry: 1000\n\n")
		s.Run(seen, func(event, version string, topics []string) bool {
			if version != "" {
				fmt.Fprintf(w, "id: %s\n", version)
			}
			if topics == nil {
				topics = []string{}
			}
			data, _ := json.Marshal(map[string][]string{"topics": topics})
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
			return w.Flush() == nil
		})
	})
	return nil
}
