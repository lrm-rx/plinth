package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
)

// RoleHandler 处理角色管理的 HTTP 请求：角色 CRUD，以及"角色-菜单/接口"授权。
// 授权保存后 Service 会同步重建该角色的 Casbin 策略（见 RoleService.SetMenus/SetAPIs）。
type RoleHandler struct {
	svc *service.RoleService
}

// NewRoleHandler 由 fx 注入角色服务；依赖由模块统一装配，Handler 不再自行 new。
func NewRoleHandler(svc *service.RoleService) *RoleHandler {
	return &RoleHandler{svc: svc}
}

// @Summary 创建角色
// @Tags 角色
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param data body service.CreateRoleRequest true "角色信息"
// @Success 200 {object} response.Response
// @Router /admin/roles [post]
func (h *RoleHandler) Create(c *gin.Context) {
	var req service.CreateRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}
	if err := h.svc.Create(c.Request.Context(), &req); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}

// @Summary 角色详情
// @Tags 角色
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色ID"
// @Success 200 {object} response.Response{data=model.SysRole}
// @Router /admin/roles/{id} [get]
func (h *RoleHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	role, err := h.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.Fail(c, errcode.ErrRoleNotFound, "角色不存在")
		return
	}
	response.OK(c, role)
}

// @Summary 更新角色
// @Tags 角色
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色ID"
// @Param data body service.UpdateRoleRequest true "更新字段"
// @Success 200 {object} response.Response
// @Router /admin/roles/{id} [put]
func (h *RoleHandler) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	var req service.UpdateRoleRequest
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

// @Summary 删除角色
// @Tags 角色
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色ID"
// @Success 200 {object} response.Response
// @Router /admin/roles/{id} [delete]
func (h *RoleHandler) Delete(c *gin.Context) {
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

// @Summary 角色列表（分页）
// @Tags 角色
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码（默认 1）"
// @Param page_size query int false "每页条数（默认 10，最大 100）"
// @Success 200 {object} response.Response
// @Router /admin/roles [get]
func (h *RoleHandler) List(c *gin.Context) {
	p := utils.GetPagination(c)
	roles, total, err := h.svc.List(c.Request.Context(), p.Page, p.PageSize)
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, gin.H{
		"list":  roles,
		"total": total,
		"page":  p.Page,
		"size":  p.PageSize,
	})
}

// @Summary 全部角色（下拉选择用）
// @Tags 角色
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response{data=[]model.SysRole}
// @Router /admin/roles/all [get]
func (h *RoleHandler) ListAll(c *gin.Context) {
	roles, err := h.svc.ListAll(c.Request.Context())
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, roles)
}

// SetMenus 为角色分配菜单；Service 内会根据菜单绑定的 API 重建该角色的 Casbin 策略。
// @Summary 给角色分配菜单
// @Description 按菜单关联的 API 自动重建该角色的 Casbin 策略。
// @Tags 角色
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色ID"
// @Param data body service.SetRoleMenusRequest true "菜单 ID 列表"
// @Success 200 {object} response.Response
// @Router /admin/roles/{id}/menus [put]
func (h *RoleHandler) SetMenus(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	var req service.SetRoleMenusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}
	if err := h.svc.SetMenus(c.Request.Context(), uint(id), req.MenuIDs); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}

// SetAPIs 直接给角色绑定接口列表（不经过菜单的补充授权方式），同样会重建 Casbin 策略。
// @Summary 直接给角色绑定接口
// @Description 不经过菜单，直接按接口列表重建该角色的 Casbin 策略。
// @Tags 角色
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色ID"
// @Param data body service.SetRoleAPIsRequest true "接口列表"
// @Success 200 {object} response.Response
// @Router /admin/roles/{id}/apis [put]
func (h *RoleHandler) SetAPIs(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	var req service.SetRoleAPIsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}
	if err := h.svc.SetAPIs(c.Request.Context(), uint(id), req.APIs); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}

// GetAPIs 返回角色当前已授权的接口列表（数据来自 Casbin 内存策略，而非数据库）。
// @Summary 角色已授权的接口列表
// @Tags 角色
// @Produce json
// @Security BearerAuth
// @Param id path int true "角色ID"
// @Success 200 {object} response.Response{data=[]service.RoleAPIItem}
// @Router /admin/roles/{id}/apis [get]
func (h *RoleHandler) GetAPIs(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	apis, err := h.svc.GetAPIs(c.Request.Context(), uint(id))
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, apis)
}
