package handler

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ListUserTimedOpen godoc
// GET /api/v1/benefits/timed-open
func (h *PaymentHandler) ListUserTimedOpen(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	if h.paymentService == nil || h.paymentService.Marketing == nil {
		response.Success(c, []service.UserTimedOpenItem{})
		return
	}
	items, err := h.paymentService.Marketing.ListUserTimedOpenCampaigns(c.Request.Context(), subject.UserID, nil)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

// PreviewTimedOpenSchedule godoc
// POST /api/v1/admin/marketing/timed-open/preview-schedule
func (h *PaymentHandler) PreviewTimedOpenSchedule(c *gin.Context) {
	if _, ok := requireAuth(c); !ok {
		return
	}
	var in struct {
		Spec service.TimedOpenCampaignSpec `json:"spec"`
		From string                        `json:"from"`
		Days int                           `json:"days"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "Invalid preview request")
		return
	}
	days, err := service.PreviewTimedOpenSchedule(in.Spec, in.From, in.Days)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, days)
}

// ListTimedOpenSchedules godoc
// GET /api/v1/admin/marketing/timed-open/:id/schedules
func (h *PaymentHandler) ListTimedOpenSchedules(c *gin.Context) {
	if _, ok := requireAuth(c); !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid campaign ID")
		return
	}
	items, err := h.paymentService.Marketing.ListTimedOpenSchedules(c.Request.Context(), id, c.Query("from"), c.Query("to"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

// OverrideTimedOpenSchedule godoc
// POST /api/v1/admin/marketing/timed-open/:id/schedules/override
func (h *PaymentHandler) OverrideTimedOpenSchedule(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid campaign ID")
		return
	}
	var in struct {
		ScheduleDate string                       `json:"schedule_date"`
		IsClosed     bool                         `json:"is_closed"`
		Windows      []service.TimedOpenTimeRange `json:"windows"`
		Reason       string                       `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "Invalid override request")
		return
	}
	out, err := h.paymentService.Marketing.OverrideTimedOpenSchedule(c.Request.Context(), subject.UserID, id, in.ScheduleDate, in.IsClosed, in.Windows, in.Reason)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

// RegenerateTimedOpenSchedule godoc
// POST /api/v1/admin/marketing/timed-open/:id/schedules/regenerate
func (h *PaymentHandler) RegenerateTimedOpenSchedule(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid campaign ID")
		return
	}
	var in struct {
		ScheduleDate string `json:"schedule_date"`
		Force        bool   `json:"force"`
		Reason       string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "Invalid regenerate request")
		return
	}
	out, err := h.paymentService.Marketing.RegenerateTimedOpenSchedule(c.Request.Context(), subject.UserID, id, in.ScheduleDate, in.Force, in.Reason)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

// EmergencyToggleTimedOpen godoc
// POST /api/v1/admin/marketing/timed-open/:id/emergency-toggle
func (h *PaymentHandler) EmergencyToggleTimedOpen(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid campaign ID")
		return
	}
	var in struct {
		Mode            string `json:"mode"`
		DurationMinutes int    `json:"duration_minutes"`
		Reason          string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "Invalid emergency toggle request")
		return
	}
	out, err := h.paymentService.Marketing.EmergencyToggleTimedOpen(c.Request.Context(), subject.UserID, id, in.Mode, in.DurationMinutes, in.Reason)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

// GetTimedOpenStats godoc
// GET /api/v1/admin/marketing/timed-open/stats
func (h *PaymentHandler) GetTimedOpenStats(c *gin.Context) {
	if _, ok := requireAuth(c); !ok {
		return
	}
	id, err := strconv.ParseInt(c.Query("campaign_id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "campaign_id is required")
		return
	}
	out, err := h.paymentService.Marketing.GetTimedOpenStats(c.Request.Context(), id, c.Query("from"), c.Query("to"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}
