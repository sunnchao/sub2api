package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUpstreamBillingRatesPassesModelFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	adminSvc := newStubAdminService()
	handler := NewAccountHandler(adminSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	router.GET("/api/v1/admin/accounts/upstream-billing-rates", handler.GetUpstreamBillingRates)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/accounts/upstream-billing-rates?page=1&page_size=20&model=gpt-5.4", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "gpt-5.4", adminSvc.lastListAccounts.model)

	recWithoutModel := httptest.NewRecorder()
	reqWithoutModel := httptest.NewRequest(http.MethodGet, "/api/v1/admin/accounts/upstream-billing-rates?page=1&page_size=20", nil)
	router.ServeHTTP(recWithoutModel, reqWithoutModel)
	require.Equal(t, http.StatusOK, recWithoutModel.Code)
}
