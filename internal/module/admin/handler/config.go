package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
)

// ConfigHandler 处理系统配置的读写 HTTP 请求。
// 配置持久化后还会同步到内存缓存（见 ConfigService），业务代码读取配置不必每次都查库。
type ConfigHandler struct {
	svc *service.ConfigService
}

// NewConfigHandler 由 fx 注入系统配置服务；依赖由模块统一装配，Handler 不再自行 new。
func NewConfigHandler(svc *service.ConfigService) *ConfigHandler {
	return &ConfigHandler{svc: svc}
}

// List 查询配置列表；带 ?group=xxx 只返回指定分组（管理界面按分组编辑配置）。
// @Summary 系统配置列表
// @Tags 系统配置
// @Produce json
// @Security BearerAuth
// @Param group query string false "只返回指定分组"
// @Success 200 {object} response.Response{data=[]model.SysConfig}
// @Router /admin/configs [get]
func (h *ConfigHandler) List(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context(), c.Query("group"))
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, list)
}

// @Summary 新增配置项
// @Tags 系统配置
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param data body service.CreateConfigRequest true "配置项"
// @Success 200 {object} response.Response
// @Router /admin/configs [post]
func (h *ConfigHandler) Create(c *gin.Context) {
	var req service.CreateConfigRequest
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

// batchUpdateConfigReq 是批量更新的请求体：一次提交多条 (key, value)。
type batchUpdateConfigReq struct {
	Items []service.ConfigItem `json:"items" binding:"required"`
}

// BatchUpdate 批量更新多条配置（对应"站点设置"这类一次保存多个字段的表单），
// Service 会在事务提交后统一同步缓存。
// @Summary 批量更新配置项
// @Description 请求体形如 {"items":[{"key":"site.name","value":"..."}]}，事务提交后统一刷新缓存。
// @Tags 系统配置
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param data body object true "批量配置项 {items: []service.ConfigItem}"
// @Success 200 {object} response.Response
// @Router /admin/configs [put]
func (h *ConfigHandler) BatchUpdate(c *gin.Context) {
	var req batchUpdateConfigReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}
	if err := h.svc.BatchUpdate(c.Request.Context(), req.Items); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}

// @Summary 更新单个配置项
// @Tags 系统配置
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "配置ID"
// @Param data body service.UpdateConfigRequest true "更新字段"
// @Success 200 {object} response.Response
// @Router /admin/configs/{id} [put]
func (h *ConfigHandler) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	var req service.UpdateConfigRequest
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

// @Summary 删除配置项
// @Tags 系统配置
// @Produce json
// @Security BearerAuth
// @Param id path int true "配置ID"
// @Success 200 {object} response.Response
// @Router /admin/configs/{id} [delete]
func (h *ConfigHandler) Delete(c *gin.Context) {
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

// Refresh 重新同步配置缓存：带 ?key=xxx 只刷新指定键；不带 key 则全量刷新。
// @Summary 刷新配置缓存
// @Description 带 key 只刷新指定键，不带则全量刷新本租户配置缓存。
// @Tags 系统配置
// @Produce json
// @Security BearerAuth
// @Param key query string false "配置键"
// @Success 200 {object} response.Response
// @Router /admin/configs/refresh [post]
func (h *ConfigHandler) Refresh(c *gin.Context) {
	if err := h.svc.Refresh(c.Request.Context(), c.Query("key")); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}
