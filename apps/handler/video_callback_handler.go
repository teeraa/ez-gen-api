package handler

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"

	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
)

const videoCallbackMaxBytes = 256 << 10

// VideoCallbackHandler receives BytePlus video task callbacks (callback_url).
type VideoCallbackHandler struct {
	facade *facade.VideoCallbackFacade
	token  [sha256.Size]byte
}

func NewVideoCallbackHandler(f *facade.VideoCallbackFacade, token string) *VideoCallbackHandler {
	return &VideoCallbackHandler{f, sha256.Sum256([]byte(token))}
}

// Register must run before the request logger is added: the path contains the secret token. It
// takes every method so that no request to this path falls through to the logger.
func (h *VideoCallbackHandler) Register(app fiber.Router, path string) {
	app.All(path+":token", h.receive)
}

func (h *VideoCallbackHandler) receive(c *fiber.Ctx) error {
	given := sha256.Sum256([]byte(c.Params("token")))
	if subtle.ConstantTimeCompare(given[:], h.token[:]) != 1 || c.Method() != fiber.MethodPost {
		return utils.Error(c, fiber.StatusNotFound, "NOT_FOUND", "Resource not found", nil)
	}
	if len(c.Body()) > videoCallbackMaxBytes {
		return utils.Error(c, fiber.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "callback is too large", nil)
	}
	var task struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if json.Unmarshal(c.Body(), &task) != nil || !h.facade.Notify(task.ID, task.Status) {
		return utils.Error(c, fiber.StatusBadRequest, "INVALID_CALLBACK", "callback is not a video task", nil)
	}
	return c.SendStatus(fiber.StatusOK)
}
