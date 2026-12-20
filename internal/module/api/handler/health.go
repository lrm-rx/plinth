// Package handler 提供对外 API 模块的 HTTP 处理器（健康检查、公开配置、文件上传）。
package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/pkg/response"
)

type HealthHandler struct{}

func NewHealthHandler() *HealthHandler {
	return &HealthHandler{}
}

// Health 是健康检查接口：负载均衡器、容器编排等探活机制会周期性调用它，
// 只要进程能正常响应并返回 ok，就认为服务存活。
// @Summary 健康检查
// @Tags 公开
// @Produce json
// @Success 200 {object} response.Response
// @Router /api/health [get]
func (h *HealthHandler) Health(c *gin.Context) {
	response.OK(c, gin.H{
		"status": "ok",
	})
}
