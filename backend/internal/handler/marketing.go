package handler

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *PaymentHandler) PreviewBenefits(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var in struct {
		Amount float64 `json:"amount"`
		Method string  `json:"payment_type"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "Invalid quote")
		return
	}
	preview, err := h.paymentService.PreviewBenefits(c.Request.Context(), subject.UserID, in.Amount, in.Method)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, preview)
}
func (h *PaymentHandler) MarketingList(kind string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := requireAuth(c)
		if !ok || subject.UserID <= 0 {
			return
		}
		uid := subject.UserID
		if admin {
			uid = 0
		}
		id, _ := strconv.ParseInt(c.Query("id"), 10, 64)
		if kind == "campaigns" && id == 0 {
			switch c.Query("type") {
			case service.CampaignTypeRechargeTokenBenefit:
				id = 1
			case service.CampaignTypeGroupTimedOpen:
				id = 2
			}
		}
		offset, _ := strconv.Atoi(c.Query("offset"))
		data, err := h.paymentService.Marketing.List(c.Request.Context(), kind, uid, id, offset)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, data)
	}
}
func (h *PaymentHandler) MarketingEdit(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := requireAuth(c)
		if !ok {
			return
		}
		var in service.MarketingEdit
		if err := c.ShouldBindJSON(&in); err != nil {
			response.BadRequest(c, "Invalid marketing action")
			return
		}
		data, err := h.paymentService.Marketing.Edit(c.Request.Context(), subject.UserID, action, in)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, data)
	}
}
func (h *PaymentHandler) ChooseBenefit(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var in struct {
		Item *int `json:"item"`
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || c.ShouldBindJSON(&in) != nil || in.Item == nil {
		response.BadRequest(c, "Choose a reward")
		return
	}
	if err = h.paymentService.Marketing.Choose(c.Request.Context(), subject.UserID, id, *in.Item); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"grant_id": id, "item": *in.Item})
}
