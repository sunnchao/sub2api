package admin

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func newAPIOrigin(c *gin.Context) string {
	c.Header("Cache-Control", "no-store")
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

func (h *NewAPIMigrationHandler) Connection(c *gin.Context) {
	origin := newAPIOrigin(c)
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		view, err := h.migrationService.ConnectionView(ctx, origin)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, view)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var in service.NewAPIConnectionInput
	if c.ShouldBindJSON(&in) != nil {
		response.ErrorFrom(c, service.ErrNewAPIConnection)
		return
	}
	view, err := h.migrationService.SaveConnection(ctx, origin, in)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, view)
}

func (h *NewAPIMigrationHandler) DiagnoseConnection(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var in service.NewAPIConnectionInput
	if c.ShouldBindJSON(&in) != nil || in.PairingCode != "" || in.Reset {
		response.ErrorFrom(c, service.ErrNewAPIConnection)
		return
	}
	result, err := h.migrationService.DiagnoseConnection(c.Request.Context(), newAPIOrigin(c), in)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *NewAPIMigrationHandler) PreviewLogo(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	var in struct {
		IssuerURL string `json:"issuer_url"`
	}
	if c.ShouldBindJSON(&in) != nil {
		response.ErrorFrom(c, service.ErrNewAPIConnection)
		return
	}
	result, err := h.migrationService.PreviewLogo(c.Request.Context(), newAPIOrigin(c), in.IssuerURL)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
