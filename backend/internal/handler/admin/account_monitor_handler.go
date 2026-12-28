package admin

import (
	"encoding/hex"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"strconv"
	"strings"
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

func (h *AccountMonitorHandler) UserSessions(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var q struct {
		User    int64  `form:"user_id" binding:"min=0"`
		Key     int64  `form:"key_id" binding:"min=0"`
		Account int64  `form:"account_id" binding:"min=0"`
		Group   int64  `form:"group_id" binding:"min=0"`
		Page    int    `form:"page,default=1" binding:"min=1,max=100000"`
		Size    int    `form:"page_size,default=20" binding:"min=1,max=100"`
		Ref     string `form:"ref" binding:"omitempty,len=64"`
		Search  string `form:"search" binding:"max=128"`
		Model   string `form:"model" binding:"max=128"`
		View    string `form:"view,default=users" binding:"oneof=users sessions access detail"`
		Sort    string `form:"sort,default=recent" binding:"oneof=recent requests peak sessions switches errors cost"`
		Result  string `form:"result" binding:"omitempty,oneof=bad retry unknown blocked cross changed unmatched queue_timeout compact"`
		From    int64  `form:"from" binding:"min=0"`
		To      int64  `form:"to" binding:"min=0"`
	}
	if c.ShouldBindQuery(&q) != nil {
		response.BadRequest(c, "Invalid session filters")
		return
	}
	if _, err := hex.DecodeString(q.Ref); err != nil || (q.View == "detail") != (q.Ref != "") || q.Ref != "" && q.User == 0 {
		response.BadRequest(c, "Expected a user and a session reference for details")
		return
	}
	end := time.Now()
	if q.To > 0 {
		end = time.UnixMilli(q.To)
	}
	start := end.Add(-24 * time.Hour)
	if q.From > 0 {
		start = time.UnixMilli(q.From)
	}
	if !end.After(start) || end.Sub(start) > 31*24*time.Hour || end.After(time.Now().Add(time.Minute)) {
		response.BadRequest(c, "Invalid session window")
		return
	}
	data, err := h.monitor.UserSessions(c.Request.Context(), service.SessionFilter{
		Start: start, End: end, User: q.User, Key: q.Key, Account: q.Account, Group: q.Group, Ref: q.Ref,
		Page: q.Page, Size: q.Size, Search: strings.TrimSpace(q.Search), Model: strings.TrimSpace(q.Model),
		View: q.View, Result: q.Result, Sort: q.Sort,
	})
	monitorResponse(c, data, err)
}
