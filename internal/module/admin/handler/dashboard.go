package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/middleware"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
)

// DashboardHandler 提供控制台首页的统计数据（当前请求租户维度）。
type DashboardHandler struct {
	svc *service.DashboardService
}

// NewDashboardHandler 由 fx 注入控制台统计服务。
func NewDashboardHandler(svc *service.DashboardService) *DashboardHandler {
	return &DashboardHandler{svc: svc}
}

// Stats 返回用户/角色/菜单/API 四类数量。
// @Summary 控制台统计（当前租户）
// @Tags 控制台
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response{data=service.DashboardStats}
// @Router /admin/dashboard/stats [get]
func (h *DashboardHandler) Stats(c *gin.Context) {
	stats, err := h.svc.Stats(c.Request.Context())
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, stats)
}

// System 返回系统实时信息（CPU/内存/主机/Go 运行时），仅平台管理员可见。
// @Summary 系统实时信息（仅平台管理员）
// @Tags 控制台
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response{data=service.SystemInfo}
// @Router /admin/dashboard/system [get]
func (h *DashboardHandler) System(c *gin.Context) {
	if !canViewSystemInfo(c) {
		response.Fail(c, errcode.ErrForbidden, "仅平台超级管理员可查看系统信息")
		return
	}
	info, err := h.svc.SystemInfoStats(c.Request.Context())
	if err != nil {
		response.Fail(c, errcode.ErrForbidden, err.Error())
		return
	}
	response.OK(c, info)
}

// systemStreamInterval 是 SSE 推送间隔。
const systemStreamInterval = 2 * time.Second

// SystemStream 以 SSE（Server-Sent Events）持续推送系统实时信息：
// 建立一条长连接后，服务端每 2 秒推送一帧 JSON，客户端断开时自动结束。
// 仅平台管理员可订阅（服务层守卫），前端使用 fetch 流式读取（可携带 Authorization 头）。
// @Summary 系统实时信息 SSE 流（仅平台管理员）
// @Description text/event-stream，每 2 秒推送一帧 JSON。
// @Tags 控制台
// @Produce text/event-stream
// @Security BearerAuth
// @Success 200 {string} string "SSE 事件流"
// @Router /admin/dashboard/system/stream [get]
func (h *DashboardHandler) SystemStream(c *gin.Context) {
	if !canViewSystemInfo(c) {
		response.Fail(c, errcode.ErrForbidden, "仅平台超级管理员可查看系统信息")
		return
	}
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		response.Fail(c, errcode.ErrServer, "当前连接不支持 SSE 推送")
		return
	}

	// 先做一次权限与数据校验：失败直接以普通 JSON 返回，不建立流。
	if _, err := h.svc.SystemInfoStats(c.Request.Context()); err != nil {
		response.Fail(c, errcode.ErrForbidden, err.Error())
		return
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")

	ctx := c.Request.Context()
	send := func() error {
		info, err := h.svc.SystemInfoStats(ctx)
		if err != nil {
			return err
		}
		data, err := json.Marshal(info)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	if err := send(); err != nil {
		return // 已断开或数据异常，直接结束
	}

	ticker := time.NewTicker(systemStreamInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return // 客户端断开 / 请求取消
		case <-ticker.C:
			if err := send(); err != nil {
				return
			}
		}
	}
}

func canViewSystemInfo(c *gin.Context) bool {
	if middleware.GetTenantID(c) != model.PlatformTenantID {
		return false
	}
	for _, code := range middleware.GetRoleCodes(c) {
		if code == model.SuperAdminRoleCode {
			return true
		}
	}
	return false
}
