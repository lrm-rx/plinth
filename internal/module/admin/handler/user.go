package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/middleware"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
	"github.com/lrm-rx/plinth/internal/tasks"
)

// UserHandler 处理用户管理的 HTTP 请求：用户的增删改查。
// 用户创建/更新涉及的角色分配、密码哈希等业务逻辑都在 UserService 中完成。
type UserHandler struct {
	svc *service.UserService
}

// NewUserHandler 由 fx 注入用户服务；依赖由模块统一装配，Handler 不再自行 new。
func NewUserHandler(svc *service.UserService) *UserHandler {
	return &UserHandler{svc: svc}
}

// @Summary 创建用户
// @Tags 用户
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param data body service.CreateUserRequest true "用户信息（密码需满足强度要求）"
// @Success 200 {object} response.Response
// @Router /admin/users [post]
func (h *UserHandler) Create(c *gin.Context) {
	var req service.CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}

	if err := h.svc.Create(c.Request.Context(), &req); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}

	// 示例：用户创建成功后，把"欢迎邮件"任务投递到任务队列异步发送。
	// 投递失败不能拖垮本次请求——用户已创建成功，邮件只是附加动作，仅记录错误日志。
	if req.Email != "" {
		if _, err := app.TaskMgr.Client.Enqueue(tasks.TypeEmailSend, tasks.EmailPayload{
			To:      req.Email,
			Subject: "欢迎注册",
			Body:    "您的账号 " + req.Username + " 已创建成功。",
		}); err != nil {
			app.Log.Errorw("enqueue welcome email failed", "username", req.Username, "err", err)
		}
	}

	response.OK(c, nil)
}

// @Summary 用户详情
// @Tags 用户
// @Produce json
// @Security BearerAuth
// @Param id path int true "用户ID"
// @Success 200 {object} response.Response{data=model.SysUser}
// @Router /admin/users/{id} [get]
func (h *UserHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}

	user, err := h.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.Fail(c, errcode.ErrUserNotFound, "用户不存在")
		return
	}
	response.OK(c, user)
}

// @Summary 更新用户
// @Tags 用户
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "用户ID"
// @Param data body service.UpdateUserRequest true "更新字段（password 留空不修改）"
// @Success 200 {object} response.Response
// @Router /admin/users/{id} [put]
func (h *UserHandler) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}

	var req service.UpdateUserRequest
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

// Delete 删除用户；currentUserID（来自 JWT 上下文）用于阻止删除自己。
// @Summary 删除用户
// @Tags 用户
// @Produce json
// @Security BearerAuth
// @Param id path int true "用户ID"
// @Success 200 {object} response.Response
// @Router /admin/users/{id} [delete]
func (h *UserHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误")
		return
	}

	if err := h.svc.Delete(c.Request.Context(), uint(id), middleware.GetUserID(c)); err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, nil)
}

// @Summary 用户列表（分页）
// @Tags 用户
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码（默认 1）"
// @Param page_size query int false "每页条数（默认 10，最大 100）"
// @Success 200 {object} response.Response
// @Router /admin/users [get]
func (h *UserHandler) List(c *gin.Context) {
	p := utils.GetPagination(c)
	users, total, err := h.svc.List(c.Request.Context(), p.Page, p.PageSize)
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}
	response.OK(c, gin.H{
		"list":  users,
		"total": total,
		"page":  p.Page,
		"size":  p.PageSize,
	})
}
