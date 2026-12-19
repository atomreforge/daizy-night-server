package handler

import (
	"fmt"
	"net/http"

	"github.com/atomreforge/daizy-night-server/internal/consts"
	mid "github.com/atomreforge/daizy-night-server/internal/middleware"
	"github.com/labstack/echo/v5"
)

// HandlePing is the authenticated heartbeat endpoint: any authenticated user
// (user or admin) may call GET /api/v1/ping and receives the server status
// message with the build version, e.g. "server ok version v0.8.3".
func (h *HandlerComplex) HandlePing(ctx *echo.Context) error {
	return mid.Respond(ctx, http.StatusOK, fmt.Sprintf("server ok version %s", consts.Version))
}
