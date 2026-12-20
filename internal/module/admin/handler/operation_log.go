package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
)

// OperationLogHandler 提供操作日志的查询与清理接口。
// 注意：日志的"写入"发生在请求链路中（见 router.go 的 OperationLog 中间件），
// 本 Handler 只负责读取和维护，不负责记录。
type OperationLogHandler struct {
	svc *service.OperationLogService
}

// NewOperationLogHandler 由 fx 注入操作日志服务；依赖由模块统一装配，Handler 不再自行 new。
func NewOperationLogHandler(svc *service.OperationLogService) *OperationLogHandler {
	return &OperationLogHandler{svc: svc}
}

// List 分页查询操作日志；过滤条件（用户名/模块/IP/成败/关键字/时间范围）由 query 参数收集。
// @Summary 操作日志列表（分页）
// @Tags 操作日志
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码（默认 1）"
// @Param page_size query int false "每页条数（默认 10，最大 100）"
// @Param username query string false "操作人用户名"
// @Param module query string false "模块"
// @Param client_ip query string false "客户端 IP"
// @Param success query string false "是否成功（true/1 或 false/0）"
// @Param keyword query string false "关键字"
// @Param start_time query string false "开始时间"
// @Param end_time query string false "结束时间"
// @Success 200 {object} response.Response
// @Router /admin/operation-logs [get]
func (h *OperationLogHandler) List(c *gin.Context) {
	p := utils.GetPagination(c)

	var success *bool
	if s := c.Query("success"); s != "" {
		b := s == "true" || s == "1"
		success = &b
	}

	list, total, err := h.svc.List(c.Request.Context(), p.Page, p.PageSize, &service.ListOperationLogRequest{
		Username:  c.Query("username"),
		Module:    c.Query("module"),
		ClientIP:  c.Query("client_ip"),
		Success:   success,
		Keyword:   c.Query("keyword"),
		StartTime: c.Query("start_time"),
		EndTime:   c.Query("end_time"),
	})
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, gin.H{
		"list":  list,
		"total": total,
		"page":  p.Page,
		"size":  p.PageSize,
	})
}

// @Summary 操作日志详情
// @Tags 操作日志
// @Produce json
// @Security BearerAuth
// @Param id path int true "日志ID"
// @Success 200 {object} response.Response{data=model.SysOperationLog}
// @Router /admin/operation-logs/{id} [get]
func (h *OperationLogHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}
	log, err := h.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.Fail(c, errcode.ErrNotFound, "日志不存在")
		return
	}
	response.OK(c, log)
}

// @Summary 删除一条操作日志
// @Tags 操作日志
// @Produce json
// @Security BearerAuth
// @Param id path int true "日志ID"
// @Success 200 {object} response.Response
// @Router /admin/operation-logs/{id} [delete]
func (h *OperationLogHandler) Delete(c *gin.Context) {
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

// Clear 清空全部操作日志（管理员维护操作）。
// @Summary 清空操作日志
// @Tags 操作日志
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Router /admin/operation-logs [delete]
func (h *OperationLogHandler) Clear(c *gin.Context) {
	if err := h.svc.Clear(c.Request.Context()); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}
