// Package handler 提供后台管理模块的各 HTTP 处理器：
// 职责为绑定/校验 HTTP 参数、调用 Service 执行业务、统一 JSON 响应。
package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
)

// APIHandler 处理"接口管理"的 HTTP 请求。
// Handler 层职责单一：绑定/校验 HTTP 参数 → 调用 Service 执行业务 → 统一 JSON 响应；
// 不直接读写数据库（数据访问在 repository 层）。
type APIHandler struct {
	svc *service.APIService
}

// NewAPIHandler 由 fx 注入接口服务；依赖由模块统一装配，Handler 不再自行 new。
func NewAPIHandler(svc *service.APIService) *APIHandler {
	return &APIHandler{svc: svc}
}

// @Summary 新增接口（API 字典）
// @Tags 接口管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param data body service.CreateAPIRequest true "接口信息"
// @Success 200 {object} response.Response
// @Router /admin/apis [post]
func (h *APIHandler) Create(c *gin.Context) {
	var req service.CreateAPIRequest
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

// @Summary 接口详情
// @Tags 接口管理
// @Produce json
// @Security BearerAuth
// @Param id path int true "接口ID"
// @Success 200 {object} response.Response{data=model.SysAPI}
// @Router /admin/apis/{id} [get]
func (h *APIHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	api, err := h.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.Fail(c, errcode.ErrNotFound, "API 不存在")
		return
	}
	response.OK(c, api)
}

// @Summary 更新接口
// @Tags 接口管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "接口ID"
// @Param data body service.UpdateAPIRequest true "更新字段"
// @Success 200 {object} response.Response
// @Router /admin/apis/{id} [put]
func (h *APIHandler) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	var req service.UpdateAPIRequest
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

// @Summary 删除接口
// @Tags 接口管理
// @Produce json
// @Security BearerAuth
// @Param id path int true "接口ID"
// @Success 200 {object} response.Response
// @Router /admin/apis/{id} [delete]
func (h *APIHandler) Delete(c *gin.Context) {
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

// List 分页查询接口列表；page/pageSize 由 utils.GetPagination 从 query 参数解析。
// @Summary 接口列表（分页）
// @Tags 接口管理
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码（默认 1）"
// @Param page_size query int false "每页条数（默认 10，最大 100）"
// @Success 200 {object} response.Response
// @Router /admin/apis [get]
func (h *APIHandler) List(c *gin.Context) {
	p := utils.GetPagination(c)
	apis, total, err := h.svc.List(c.Request.Context(), p.Page, p.PageSize)
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, gin.H{
		"list":  apis,
		"total": total,
		"page":  p.Page,
		"size":  p.PageSize,
	})
}

// ListAll 返回全部接口（不分页），供"菜单绑定接口"等下拉选择场景使用。
// @Summary 全部接口（不分页）
// @Tags 接口管理
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response{data=[]model.SysAPI}
// @Router /admin/apis/all [get]
func (h *APIHandler) ListAll(c *gin.Context) {
	apis, err := h.svc.ListAll(c.Request.Context())
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, apis)
}
