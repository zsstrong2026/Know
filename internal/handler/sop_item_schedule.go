// sop_item_schedule.go 是事项级定时的 HTTP 端点：加入清单、移出清单、配置频率、暂停/恢复。
//
// 与项目级批量触发（/projects/:id/trigger-config）是两套互斥的能力，别混：
//   - 事项级：单个事项按自己的频率重复执行，准入是「最近一轮 run 成功过」；
//   - 项目级：给本项目还没跑过 SOP 的事项自动派发第一轮（此后交给事项级）。
//
// 四个端点都属 manage_sop（改的是「配置」而不是「跑一次」）。
package handler

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/types"
)

// sopItemSchedulePayload 配置频率的请求体（once_at 用 RFC3339）。
type sopItemSchedulePayload struct {
	Mode        string `json:"mode"`
	IntervalKey string `json:"interval_key"`
	Cron        string `json:"cron"`
	Timezone    string `json:"timezone"`
	// OnceAt 只有 mode=once 时有效；用字符串接住，交给 types 层统一报可读错误。
	OnceAt string `json:"once_at"`
	Owner  string `json:"owner"`
}

// JoinItemSchedule 把事项加进定时清单（第一阶段：待配置，还没开始跑）。
func (h *SOPHandler) JoinItemSchedule(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 {
		return
	}
	if h.schedule == nil {
		sopAbort(c, sopClientf("定时事项服务未就绪"))
		return
	}
	var req struct {
		Owner string `json:"owner"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	it, err := h.schedule.Join(c.Request.Context(), tenantID, c.Param("id"), req.Owner)
	if err != nil {
		sopFail(c, err, "事项不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": it})
}

// LeaveItemSchedule 把事项移出定时清单：只清调度配置，事项本身与运行历史都保留。
func (h *SOPHandler) LeaveItemSchedule(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 {
		return
	}
	if h.schedule == nil {
		sopAbort(c, sopClientf("定时事项服务未就绪"))
		return
	}
	it, err := h.schedule.Leave(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "事项不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": it})
}

// UpdateItemSchedule 配置频率并启用（第二阶段）。重复调用即「改频率」，会清零连续失败计数。
func (h *SOPHandler) UpdateItemSchedule(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 {
		return
	}
	if h.schedule == nil {
		sopAbort(c, sopClientf("定时事项服务未就绪"))
		return
	}
	var req sopItemSchedulePayload
	if !sopBindJSON(c, &req) {
		return
	}
	spec := types.SopItemScheduleSpec{
		Mode:        strings.TrimSpace(req.Mode),
		IntervalKey: strings.TrimSpace(req.IntervalKey),
		Cron:        strings.TrimSpace(req.Cron),
		Timezone:    strings.TrimSpace(req.Timezone),
		Owner:       strings.TrimSpace(req.Owner),
	}
	if strings.TrimSpace(req.OnceAt) != "" {
		at, err := time.Parse(time.RFC3339, req.OnceAt)
		if err != nil {
			sopAbort(c, sopClientf("once_at 时间格式不合法：%s（需 RFC3339，如 2026-12-20T09:00:00+08:00）", req.OnceAt))
			return
		}
		spec.OnceAt = &at
	}
	it, err := h.schedule.Configure(c.Request.Context(), tenantID, c.Param("id"), spec)
	if err != nil {
		sopFail(c, err, "事项不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": it})
}

// SetItemScheduleState 暂停 / 恢复定时；恢复时按当前时刻重算下次运行，不补跑暂停期间的槽。
func (h *SOPHandler) SetItemScheduleState(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 {
		return
	}
	if h.schedule == nil {
		sopAbort(c, sopClientf("定时事项服务未就绪"))
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !sopBindJSON(c, &req) {
		return
	}
	it, err := h.schedule.SetEnabled(c.Request.Context(), tenantID, c.Param("id"), req.Enabled)
	if err != nil {
		sopFail(c, err, "事项不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": it})
}

// ListItemScheduleSkips 最近 24 小时被跳过的定时（运行记录页顶部提示条 + 「查看原因」）。
func (h *SOPHandler) ListItemScheduleSkips(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 {
		return
	}
	if h.schedule == nil {
		sopAbort(c, sopClientf("定时事项服务未就绪"))
		return
	}
	list, err := h.schedule.RecentSkips(c.Request.Context(), tenantID)
	if err != nil {
		sopFail(c, err, "")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}
