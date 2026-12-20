package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/repository"
)

// TenantOptionsHandler 提供公开的“启用租户列表”接口（登录页租户下拉用）。
type TenantOptionsHandler struct {
	tenantRepo *repository.TenantRepo
}

// NewTenantOptionsHandler 由 fx 注入租户仓储。
func NewTenantOptionsHandler(tenantRepo *repository.TenantRepo) *TenantOptionsHandler {
	return &TenantOptionsHandler{tenantRepo: tenantRepo}
}

// tenantOption 是返回给登录页的租户选项（只暴露 id/code/name，不暴露内部备注等字段）。
type tenantOption struct {
	ID   uint   `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// Options 返回全部启用中的租户（含平台租户，id=0/code=platform），
// 按 id 升序排列。登录页据此渲染“租户选择”下拉，选中的 code 随登录请求提交。
// @Summary 启用中的租户列表（登录页下拉用）
// @Tags 公开
// @Produce json
// @Success 200 {object} response.Response
// @Router /api/tenants [get]
func (h *TenantOptionsHandler) Options(c *gin.Context) {
	list, err := h.tenantRepo.ListEnabled(c.Request.Context())
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	out := make([]tenantOption, 0, len(list))
	for i := range list {
		out = append(out, tenantOption{ID: list[i].ID, Code: list[i].Code, Name: list[i].Name})
	}
	// 单租户模式：只暴露平台租户一项，登录页无需展示租户选择。
	if !app.Cfg.Tenancy.Enabled {
		platform := make([]tenantOption, 0, 1)
		for _, t := range out {
			if t.Code == model.PlatformTenantCode {
				platform = append(platform, t)
				break
			}
		}
		if len(platform) == 0 {
			platform = append(platform, tenantOption{ID: model.PlatformTenantID, Code: model.PlatformTenantCode, Name: "平台"})
		}
		response.OK(c, platform)
		return
	}
	response.OK(c, out)
}
