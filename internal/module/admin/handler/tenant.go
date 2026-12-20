package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
)

// TenantHandler 处理“租户管理”的 HTTP 请求（仅平台超级管理员可访问，
// 权限由 RBAC 策略控制：租户管理菜单与接口只授权给平台租户）。
// 创建租户会自动复制平台菜单模板并建立租户超管账号（见 TenantService）。
type TenantHandler struct {
	svc *service.TenantService
}

// NewTenantHandler 由 fx 注入租户服务。
func NewTenantHandler(svc *service.TenantService) *TenantHandler {
	return &TenantHandler{svc: svc}
}

// @Summary 租户列表（分页）
// @Tags 租户
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码（默认 1）"
// @Param page_size query int false "每页条数（默认 10，最大 100）"
// @Success 200 {object} response.Response
// @Router /admin/tenants [get]
func (h *TenantHandler) List(c *gin.Context) {
	p := utils.GetPagination(c)
	list, total, err := h.svc.List(c.Request.Context(), p.Page, p.PageSize)
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, gin.H{"list": list, "total": total})
}

// @Summary 租户详情
// @Tags 租户
// @Produce json
// @Security BearerAuth
// @Param id path int true "租户ID"
// @Success 200 {object} response.Response{data=model.SysTenant}
// @Router /admin/tenants/{id} [get]
func (h *TenantHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	tenant, err := h.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.NotFound(c, err.Error())
		return
	}
	response.OK(c, tenant)
}

// @Summary 创建租户
// @Description 自动复制平台菜单模板、创建租户超管账号并同步授权策略。仅平台超管可用。
// @Tags 租户
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param data body service.CreateTenantRequest true "租户信息"
// @Success 200 {object} response.Response{data=model.SysTenant}
// @Router /admin/tenants [post]
func (h *TenantHandler) Create(c *gin.Context) {
	var req service.CreateTenantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}
	tenant, err := h.svc.Create(c.Request.Context(), &req)
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, tenant)
}

// @Summary 更新租户
// @Tags 租户
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "租户ID"
// @Param data body service.UpdateTenantRequest true "更新字段"
// @Success 200 {object} response.Response
// @Router /admin/tenants/{id} [put]
func (h *TenantHandler) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	var req service.UpdateTenantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}
	if err := h.svc.Update(c.Request.Context(), uint(id), &req); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}

// @Summary 删除租户
// @Tags 租户
// @Produce json
// @Security BearerAuth
// @Param id path int true "租户ID"
// @Success 200 {object} response.Response
// @Router /admin/tenants/{id} [delete]
func (h *TenantHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	if err := h.svc.Delete(c.Request.Context(), uint(id)); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}

// Menus 返回“平台模板可分配菜单树 + 该租户当前已分配集合”，
// 供平台在租户管理中做“功能分配”勾选（仅平台超管可用）。
// @Summary 租户当前功能分配详情
// @Description 返回平台可分配菜单树与目标租户当前已分配集合。
// @Tags 租户
// @Produce json
// @Security BearerAuth
// @Param id path int true "租户ID"
// @Success 200 {object} response.Response
// @Router /admin/tenants/{id}/menus [get]
func (h *TenantHandler) Menus(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	view, err := h.svc.TenantMenus(c.Request.Context(), uint(id))
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, view)
}

// AssignMenus 保存平台给该租户分配的菜单/模块白名单（仅平台超管可用）。
// @Summary 保存租户功能分配
// @Description 以菜单 ID 集合收敛该租户的菜单与授权（白名单）。
// @Tags 租户
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "租户ID"
// @Param data body service.AssignTenantMenusRequest true "菜单 ID 列表"
// @Success 200 {object} response.Response
// @Router /admin/tenants/{id}/menus [put]
func (h *TenantHandler) AssignMenus(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	var req service.AssignTenantMenusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}
	if err := h.svc.AssignTenantMenus(c.Request.Context(), uint(id), req.MenuIDs); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}
