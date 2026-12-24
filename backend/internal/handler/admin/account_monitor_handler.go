package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"strconv"
	"time"
)

type AccountMonitorHandler struct {
	monitor *service.AccountMonitorService
}

func NewAccountMonitorHandler(monitor *service.AccountMonitorService) *AccountMonitorHandler {
	return &AccountMonitorHandler{monitor: monitor}
}

func (h *AccountMonitorHandler) Dashboard(c *gin.Context) {
	data, err := h.monitor.Snapshot(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, data)
}

func (h *AccountMonitorHandler) Live(c *gin.Context) {
	data, err := h.monitor.Live(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, data)
}

func (h *AccountMonitorHandler) Analysis(c *gin.Context) {
	duration := map[string]time.Duration{"5m": 5 * time.Minute, "1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}[c.DefaultQuery("window", "24h")]
	id, err := strconv.ParseInt(c.DefaultQuery("account_id", "0"), 10, 64)
	if err != nil || id < 0 || duration == 0 {
		response.BadRequest(c, "Invalid monitor window or account")
		return
	}
	data, err := h.monitor.Analysis(c.Request.Context(), duration, id, c.Query("dimension"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, data)
}

func monitorResponse(c *gin.Context, data any, err error) {
	c.Header("Cache-Control", "no-store")
	switch err {
	case nil:
		response.Success(c, data)
	case service.ErrMonitorPolicy:
		response.BadRequest(c, "Invalid monitor settings or unavailable WeCom robot")
	case service.ErrMonitorConflict:
		response.Error(c, 409, "Policy changed or incompatible rule selected. Refresh the page.")
	default:
		response.ErrorFrom(c, err)
	}
}
func (h *AccountMonitorHandler) Settings(c *gin.Context) {
	data, err := h.monitor.Settings(c.Request.Context())
	monitorResponse(c, data, err)
}
func (h *AccountMonitorHandler) Save(c *gin.Context) {
	var p service.MonitorPolicy
	if c.ShouldBindJSON(&p) != nil {
		response.BadRequest(c, "Invalid monitor settings")
		return
	}
	monitorResponse(c, true, h.monitor.SavePolicy(c.Request.Context(), p))
}
func (h *AccountMonitorHandler) Jobs(c *gin.Context) {
	var req struct {
		Plans  []int64 `json:"plans"`
		Cancel bool    `json:"cancel"`
	}
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid plan list")
		return
	}
	n, err := h.monitor.Jobs(c.Request.Context(), req.Plans, req.Cancel)
	monitorResponse(c, gin.H{"count": n}, err)
}
func (h *AccountMonitorHandler) History(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		response.BadRequest(c, "Invalid plan")
		return
	}
	data, err := h.monitor.History(c.Request.Context(), id)
	monitorResponse(c, data, err)
}
func (h *AccountMonitorHandler) Report(c *gin.Context) {
	n, err := strconv.Atoi(c.DefaultQuery("days_ago", "1"))
	if err != nil {
		response.BadRequest(c, "Invalid day")
		return
	}
	data, err := h.monitor.Report(c.Request.Context(), n)
	monitorResponse(c, data, err)
}
