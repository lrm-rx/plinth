package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/middleware"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
)

// MenuHandler 处理菜单管理的 HTTP 请求：菜单 CRUD、完整菜单树、当前用户菜单树。
// 菜单既用于前端导航，也是"角色-接口"授权的中间载体（菜单上可挂 API 与权限标识）。
type MenuHandler struct {
	svc *service.MenuService
}

// NewMenuHandler 由 fx 注入菜单服务；依赖由模块统一装配，Handler 不再自行 new。
func NewMenuHandler(svc *service.MenuService) *MenuHandler {
	return &MenuHandler{svc: svc}
}

// Create 新增菜单；未显式传 status/visible 时默认 1（启用、可见）。
// @Summary 新增菜单
// @Tags 菜单
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param data body service.CreateMenuRequest true "菜单信息"
// @Success 200 {object} response.Response
// @Router /admin/menus [post]
func (h *MenuHandler) Create(c *gin.Context) {
	var req service.CreateMenuRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}
	if req.Status == 0 {
		req.Status = 1
	}
	if req.Visible == 0 {
		req.Visible = 1
	}

	if err := h.svc.Create(c.Request.Context(), &req); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}

// @Summary 菜单详情
// @Tags 菜单
// @Produce json
// @Security BearerAuth
// @Param id path int true "菜单ID"
// @Success 200 {object} response.Response{data=model.SysMenu}
// @Router /admin/menus/{id} [get]
func (h *MenuHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}

	menu, err := h.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.Fail(c, errcode.ErrMenuNotFound, "菜单不存在")
		return
	}
	response.OK(c, menu)
}

// @Summary 更新菜单
// @Tags 菜单
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "菜单ID"
// @Param data body service.UpdateMenuRequest true "更新字段"
// @Success 200 {object} response.Response
// @Router /admin/menus/{id} [put]
func (h *MenuHandler) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}

	var req service.UpdateMenuRequest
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

// @Summary 删除菜单
// @Tags 菜单
// @Produce json
// @Security BearerAuth
// @Param id path int true "菜单ID"
// @Success 200 {object} response.Response
// @Router /admin/menus/{id} [delete]
func (h *MenuHandler) Delete(c *gin.Context) {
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

// GetTree 返回完整菜单树（管理端"菜单管理"页面使用）。
// @Summary 完整菜单树（管理端）
// @Tags 菜单
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Router /admin/menus/tree [get]
func (h *MenuHandler) GetTree(c *gin.Context) {
	tree, err := h.svc.GetTree(c.Request.Context())
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, tree)
}

// GetUserMenuTree 返回当前登录用户可见的菜单树（前端左侧导航使用）。
// @Summary 当前用户可见菜单树（左侧导航）
// @Tags 菜单
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Router /admin/menus/user [get]
func (h *MenuHandler) GetUserMenuTree(c *gin.Context) {
	userID := middleware.GetUserID(c)
	tree, err := h.svc.GetUserMenuTree(c.Request.Context(), userID)
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, tree)
}
