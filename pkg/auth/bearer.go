package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"os"
	"strings"

	"github.com/labstack/echo/v4"
)

// MinTokenLength is the shortest service token that is accepted
// (`openssl rand -hex 32` gives 64 characters).
const MinTokenLength = 32

// BearerGuard checks a static service token. Two values can be valid at once so
// a token can be rotated. There is no default: with nothing configured every
// request is refused.
type BearerGuard struct {
	env      string
	digests  [][sha256.Size]byte
	Warnings []string
}

// BearerGuardFromEnv reads the tokens from env and env+"_PREVIOUS".
func BearerGuardFromEnv(env string) *BearerGuard {
	g := &BearerGuard{env: env}
	for _, name := range []string{env, env + "_PREVIOUS"} {
		value := strings.TrimSpace(os.Getenv(name))
		switch {
		case value == "":
		case len(value) < MinTokenLength:
			g.Warnings = append(g.Warnings, name+" is shorter than 32 characters and is ignored")
		default:
			g.digests = append(g.digests, sha256.Sum256([]byte(value)))
		}
	}
	if len(g.digests) == 0 {
		g.Warnings = append(g.Warnings, g.disabledReason())
	}
	return g
}

func (g *BearerGuard) disabledReason() string {
	return g.env + " is not set (or too short); endpoint disabled"
}

// allows compares digests, so the comparison time does not depend on the token.
func (g *BearerGuard) allows(header string) bool {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	presented := sha256.Sum256([]byte(strings.TrimSpace(token)))
	match := 0
	for _, digest := range g.digests {
		match |= subtle.ConstantTimeCompare(presented[:], digest[:])
	}
	return match == 1
}

// Allows reports whether an Authorization header carries one of the tokens.
func (g *BearerGuard) Allows(header string) bool {
	return g.allows(header)
}

// Middleware rejects a request before its body is read.
func (g *BearerGuard) Middleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if len(g.digests) == 0 {
				return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": g.disabledReason()})
			}
			if !g.allows(c.Request().Header.Get(echo.HeaderAuthorization)) {
				c.Response().Header().Set(echo.HeaderWWWAuthenticate, "Bearer")
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			}
			return next(c)
		}
	}
}
