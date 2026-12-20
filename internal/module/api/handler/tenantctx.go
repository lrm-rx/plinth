package handler

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

// resolveTenantContext 为“无需登录”的公开接口解析当前请求所属租户：
// 依次取查询参数 tenant_code、请求头 X-Tenant-Code、表单字段 tenant_code；
// 缺省或等于平台编码时落在平台租户(0)。解析失败（编码不存在/租户停用）
// 时也回退到平台租户，保证公开接口始终可用（公开内容本身不含敏感数据）。
// 返回的 ctx 已携带租户，可直接传给 setting/仓储层做租户内读取。
func resolveTenantContext(c *gin.Context, tenantRepo *repository.TenantRepo) context.Context {
	// 单租户模式：忽略 tenant_code / X-Tenant-Code，固定使用平台租户(0)。
	if !app.Cfg.Tenancy.Enabled {
		return repository.WithTenant(c.Request.Context(), model.PlatformTenantID)
	}
	code := strings.TrimSpace(c.Query("tenant_code"))
	if code == "" {
		code = strings.TrimSpace(c.GetHeader("X-Tenant-Code"))
	}
	if code == "" {
		code = strings.TrimSpace(c.PostForm("tenant_code"))
	}
	if code == "" || code == model.PlatformTenantCode {
		return repository.WithTenant(c.Request.Context(), model.PlatformTenantID)
	}
	if tenantRepo != nil {
		if t, err := tenantRepo.GetByCode(context.Background(), code); err == nil && t.Status == 1 {
			return repository.WithTenant(c.Request.Context(), t.ID)
		}
	}
	return repository.WithTenant(c.Request.Context(), model.PlatformTenantID)
}
