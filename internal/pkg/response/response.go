// Package response 提供统一的 HTTP JSON 响应封装：
// 所有接口返回 {code, message, data} 结构（结构说明见 Response）。
package response

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Response 是统一的 JSON 响应结构：Code 为业务码（0 表示成功，非 0 表示失败），
// Message 为提示文案，Data 为业务数据（失败时通常为空）。常用业务码的分域定义见 errcode 包。
// 注意 HTTP 状态码与业务码相互独立：业务失败时 HTTP 状态码往往仍是 200，
// 调用方应以 Code 判断业务是否成功。
type Response struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data"`
}

// OK 返回 HTTP 200 与业务码 0 的成功响应，data 可为 nil。
func OK(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code:    0,
		Message: "success",
		Data:    data,
	})
}

// OKWithMessage 与 OK 相同，但允许自定义提示文案。
func OKWithMessage(c *gin.Context, msg string, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code:    0,
		Message: msg,
		Data:    data,
	})
}

// Fail 返回业务失败响应：HTTP 状态码仍为 200，错误信息通过 body 的 code 与 message 传递。
func Fail(c *gin.Context, code int, msg string) {
	c.JSON(http.StatusOK, Response{
		Code:    code,
		Message: msg,
	})
}

// FailWithData 与 Fail 相同，但允许附带业务数据
// （例如“用户名在多个租户存在”时把候选租户列表放进 data，供前端弹出选择）。
func FailWithData(c *gin.Context, code int, msg string, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code:    code,
		Message: msg,
		Data:    data,
	})
}

// FailWithStatus 与 Fail 的区别在于允许显式指定 HTTP 状态码（如 400、500）。
func FailWithStatus(c *gin.Context, httpStatus int, code int, msg string) {
	c.JSON(httpStatus, Response{
		Code:    code,
		Message: msg,
	})
}

// Unauthorized 以 HTTP 401 响应“未认证”，并调用 c.Abort() 终止后续处理链，常用于登录失效等场景。
func Unauthorized(c *gin.Context, msg string) {
	c.JSON(http.StatusUnauthorized, Response{
		Code:    401,
		Message: msg,
	})
	c.Abort()
}

// Forbidden 以 HTTP 403 响应“已认证但权限不足”，并终止后续处理链。
func Forbidden(c *gin.Context, msg string) {
	c.JSON(http.StatusForbidden, Response{
		Code:    403,
		Message: msg,
	})
	c.Abort()
}

// NotFound 以 HTTP 404 响应“资源不存在”，并终止后续处理链。
func NotFound(c *gin.Context, msg string) {
	c.JSON(http.StatusNotFound, Response{
		Code:    404,
		Message: msg,
	})
	c.Abort()
}
