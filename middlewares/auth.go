package middlewares

import (
	"context"
	"log"
	"strings"

	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type JWTClaims struct {
	Plan string `json:"plan"`
	// SessionVersion is the user's version when the token was issued; 0 in tokens from before versions.
	SessionVersion int `json:"sv"`
	jwt.RegisteredClaims
}

// SessionCheck reports whether a user's token of this session version still counts.
type SessionCheck func(ctx context.Context, userID string, version int) (bool, error)

// JWTAuth accepts valid access tokens; checks can also refuse tokens whose sign-in was ended.
func JWTAuth(secret string, checks ...SessionCheck) fiber.Handler {
	return func(c *fiber.Ctx) error {
		authHeader := c.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			return respondUnauthorized(c)
		}

		tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
		token, err := jwt.ParseWithClaims(tokenStr, &JWTClaims{}, func(t *jwt.Token) (any, error) {
			if t.Method != jwt.SigningMethodHS256 || len(secret) < 32 {
				return nil, fiber.ErrUnauthorized
			}
			return []byte(secret), nil
		}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
		if err != nil || !token.Valid {
			return respondUnauthorized(c)
		}

		claims, ok := token.Claims.(*JWTClaims)
		if !ok {
			return respondUnauthorized(c)
		}

		userID := claims.Subject
		if _, err := uuid.Parse(userID); err != nil {
			return respondUnauthorized(c)
		}

		for _, check := range checks {
			ok, err := check(c.Context(), userID, claims.SessionVersion)
			if err != nil {
				log.Printf("auth: %v", err)
				return utils.Error(c, fiber.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "ตรวจสอบการเข้าสู่ระบบไม่ได้ กรุณาลองอีกครั้ง", nil)
			}
			if !ok {
				return respondUnauthorized(c)
			}
		}

		c.Locals("userID", userID)
		c.Locals("userPlan", claims.Plan)
		return c.Next()
	}
}

// DevAuth injects a fixed dev userID so handlers work without a real JWT.
// Use ONLY in development — never enable in production.
func DevAuth(devUserID string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Locals("userID", devUserID)
		c.Locals("userPlan", "dev")
		return c.Next()
	}
}

func respondUnauthorized(c *fiber.Ctx) error {
	return utils.Error(c, fiber.StatusUnauthorized, "UNAUTHORIZED", "กรุณาเข้าสู่ระบบเพื่อใช้งาน", nil)
}
