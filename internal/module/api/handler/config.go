package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/repository"
)

type ConfigHandler struct {
	repo       *repository.ConfigRepo
	tenantRepo *repository.TenantRepo
}

// NewConfigHandler 由 fx 注入系统配置仓储与租户仓储（公开配置按租户读取）。
func NewConfigHandler(repo *repository.ConfigRepo, tenantRepo *repository.TenantRepo) *ConfigHandler {
	return &ConfigHandler{repo: repo, tenantRepo: tenantRepo}
}

// Public 返回当前请求租户（tenant_code，默认平台）下所有 is_public 配置项的
// key→value 映射，供未登录的 SPA 前端引导启动时使用
// （例如登录页上的站点名称 / Logo——不同租户的登录页可呈现各自配置）。
// @Summary 公开配置项
// @Description 返回当前租户下所有 is_public 的配置 key→value；租户由 tenant_code 查询参数 / X-Tenant-Code 头识别，缺省为平台租户。单租户模式下固定平台租户。
// @Tags 公开
// @Produce json
// @Param tenant_code query string false "租户编码（可选）"
// @Success 200 {object} response.Response
// @Router /api/configs/public [get]
func (h *ConfigHandler) Public(c *gin.Context) {
	// 沿用请求上下文做查询：一旦请求被取消或超时，数据库操作也会随之中止；
	// 租户由 resolveTenantContext 解析后写入 context，仓储层自动按租户过滤。
	ctx := resolveTenantContext(c, h.tenantRepo)
	list, err := h.repo.ListPublic(ctx)
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	out := make(map[string]string, len(list))
	for i := range list {
		out[list[i].Key] = list[i].Value
	}
	response.OK(c, out)
}
