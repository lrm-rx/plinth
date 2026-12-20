package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

// maxBodyCapture 限制每条操作日志最多保存多少请求/响应字节，
// 防止超大报文拖垮内存或撑爆单行数据库记录。
const maxBodyCapture = 8 << 10 // 8KB

const redactedBodyPlaceholder = "[请求或响应体超过 8KB 或无法解析，已跳过内容记录]"

// writeLogTimeout 给「同步写日志」设置超时上限，
// 避免数据库变慢时把整个响应返回流程无限期拖住。
const writeLogTimeout = 3 * time.Second

// sensitiveKeys 是需要脱敏的敏感字段名：只要出现在被捕获的 JSON 请求/响应体中，
// 其值就会被替换为 "***"（键名匹配忽略大小写，见 redactValue）。
var sensitiveKeys = map[string]struct{}{
	"password":         {},
	"old_password":     {},
	"new_password":     {},
	"confirm_password": {},
	"token":            {},
	"secret":           {},
	"access_token":     {},
	"refresh_token":    {},
}

type apiMeta struct {
	module string
	action string
}

// OperationLog 把每个「变更型」管理请求（POST/PUT/DELETE/PATCH）写入
// sys_operation_log 审计表。注册顺序有讲究：必须放在 AdminAuth 之后
// （否则拿不到操作人是谁），且放在 CasbinRBAC 之前（这样即使请求因无权限
// 被拒绝，也能留下审计记录）。
//
// 日志写入是同步的，但遵循尽力而为原则：写失败只记录到应用日志，
// 绝不会让业务请求跟着失败。
//
// 「路由 → 模块/动作」的元数据在启动时一次性从 sys_api 表加载；
// 运行期新增的 API 需要重启服务才能让日志带上 module/action
// （不影响日志本身，只是这两列会为空）。
func OperationLog() gin.HandlerFunc {
	repo := repository.NewOperationLogRepo()
	meta := loadAPIMeta()

	return func(c *gin.Context) {
		if !shouldLog(c.Request.Method) {
			c.Next()
			return
		}

		start := time.Now()
		reqParams := captureRequest(c)

		// 用 bodyLogWriter 包一层 ResponseWriter：把响应写给客户端的同时，
		// 额外缓存一份到内存，供请求结束后做脱敏、解析与入库；对下游处理器完全透明。
		blw := &bodyLogWriter{ResponseWriter: c.Writer, body: &bytes.Buffer{}}
		c.Writer = blw

		c.Next()

		// 以「方法 + 路由模板」为键，取出该接口的模块/动作元数据（见 loadAPIMeta）。
		m := meta[c.Request.Method+" "+c.FullPath()]
		bizCode, bizMsg := parseBizResult(blw.body.Bytes())
		status := c.Writer.Status()

		entry := &model.SysOperationLog{
			TraceID:    c.GetString("trace_id"),
			UserID:     GetUserID(c),
			Username:   GetUsername(c),
			RoleCodes:  strings.Join(GetRoleCodes(c), ","),
			Module:     m.module,
			Action:     m.action,
			Method:     c.Request.Method,
			Route:      c.FullPath(),
			Path:       c.Request.URL.Path,
			TargetID:   c.Param("id"),
			ReqParams:  reqParams,
			RespParams: captureResponse(blw.body.Bytes()),
			Status:     status,
			BizCode:    bizCode,
			Success:    status == http.StatusOK && bizCode == 0,
			ClientIP:   c.ClientIP(),
			UserAgent:  c.Request.UserAgent(),
			LatencyMs:  time.Since(start).Milliseconds(),
		}
		if !entry.Success {
			entry.ErrorMsg = bizMsg
		}

		// 写库使用独立的 context：请求的 context 此刻可能已被取消（如客户端断开），
		// 并配合 writeLogTimeout 超时——日志绝不允许阻塞响应返回。
		// 同时把当前请求的租户注入该 context，使审计日志正确归属到对应租户。
		ctx, cancel := logWriteCtxForTenant(GetTenantID(c))
		defer cancel()
		if err := repo.Create(ctx, entry); err != nil {
			app.Log.Errorw("write operation log failed", "path", entry.Path, "err", err)
		}
	}
}

// logWriteCtxForTenant 构造审计日志专用的写库 context：基于 writeLogTimeout 超时，
// 并把 gin.Context 中已鉴权得到的租户写进去（未登录的公开事件记到平台租户）。
func logWriteCtxForTenant(tenantID uint) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), writeLogTimeout)
	return repository.WithTenant(ctx, tenantID), cancel
}

// RecordLogin 显式记录一条认证事件（登录/登出）到审计表。
// 登录接口属于公开路由，没有挂 AdminAuth/OperationLog 中间件，且登录失败时
// 根本不存在已认证用户、走不到通用审计——因此由认证处理器主动调用本函数记录。
// 写入同样为尽力而为，失败不影响登录结果。
func RecordLogin(c *gin.Context, tenantID uint, action string, userID uint, username string, success bool, errMsg string) {
	entry := &model.SysOperationLog{
		TraceID:   c.GetString("trace_id"),
		UserID:    userID,
		Username:  username,
		Module:    "认证",
		Action:    action,
		Method:    c.Request.Method,
		Route:     c.FullPath(),
		Path:      c.Request.URL.Path,
		Status:    c.Writer.Status(),
		Success:   success,
		ErrorMsg:  errMsg,
		ClientIP:  c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
	}
	ctx, cancel := logWriteCtxForTenant(tenantID)
	defer cancel()
	if err := repository.NewOperationLogRepo().Create(ctx, entry); err != nil {
		app.Log.Errorw("write login log failed", "username", username, "err", err)
	}
}

func shouldLog(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
		return true
	default:
		return false
	}
}

// captureRequest 读取（受上限截断的）请求体，随后把请求体还原给业务处理器使用，
// 并返回形如 {"query":..., "body":...} 的 JSON 字符串，其中敏感字段已脱敏。
// 只捕获 JSON 与 urlencoded 类型的请求体（文件上传等二进制内容直接跳过）。
func captureRequest(c *gin.Context) string {
	var bodyStr string
	ct := c.ContentType()
	if c.Request.Body != nil && (strings.Contains(ct, "application/json") || strings.Contains(ct, "x-www-form-urlencoded")) {
		buf, _ := io.ReadAll(io.LimitReader(c.Request.Body, maxBodyCapture+1))
		// 还原请求体：已读出的前缀 + 尚未读到的剩余部分重新拼回 Body，
		// 这样即使请求体超出捕获上限，处理器读到的仍是完整内容。
		c.Request.Body = io.NopCloser(io.MultiReader(bytes.NewReader(buf), c.Request.Body))
		if len(buf) > maxBodyCapture {
			// 绝不保存被截断的原始前缀：截断可能破坏 JSON 结构，使敏感字段绕过脱敏。
			bodyStr = redactedBodyPlaceholder
		} else if strings.Contains(ct, "application/json") {
			bodyStr = redactJSON(buf)
		} else {
			bodyStr = redactForm(string(buf))
		}
	}

	out := make(map[string]string, 2)
	if q := c.Request.URL.RawQuery; q != "" {
		out["query"] = q
	}
	if bodyStr != "" {
		out["body"] = bodyStr
	}
	if len(out) == 0 {
		return ""
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// captureResponse 把响应体包装成 JSON 字符串并做脱敏；
// 响应体超过上限（与 maxBodyCapture 相同）时不存全文，只记录提示与 truncated
// 标记，避免把大响应原样塞进日志。
func captureResponse(respBody []byte) string {
	if len(respBody) == 0 {
		return ""
	}

	out := make(map[string]string, 2)
	if len(respBody) > maxBodyCapture {
		out["body"] = "响应内容超过 8KB，已跳过完整记录"
		out["truncated"] = "true"
	} else {
		out["body"] = redactJSON(respBody)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// redactJSON 递归地对 JSON 对象中的敏感键做脱敏（值替换为 ***）。
// 解析失败时原样返回原始字节（此时内容已由调用方做过长度截断，风险可控）。
func redactJSON(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		// 无法可靠解析就无法可靠脱敏，宁可丢弃内容也不能把明文敏感字段落库。
		return redactedBodyPlaceholder
	}
	redactValue(v)
	b, err := json.Marshal(v)
	if err != nil {
		return redactedBodyPlaceholder
	}
	return string(b)
}

// redactForm 对 x-www-form-urlencoded 正文中的敏感字段做脱敏。
func redactForm(raw string) string {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return redactedBodyPlaceholder
	}
	for key := range values {
		if _, ok := sensitiveKeys[strings.ToLower(key)]; ok {
			values[key] = []string{"***"}
		}
	}
	return values.Encode()
}

func redactValue(v interface{}) {
	switch t := v.(type) {
	case map[string]interface{}:
		for k := range t {
			if _, ok := sensitiveKeys[strings.ToLower(k)]; ok {
				t[k] = "***"
			} else {
				redactValue(t[k])
			}
		}
	case []interface{}:
		for _, item := range t {
			redactValue(item)
		}
	}
}

// parseBizResult 从响应体中解析统一的 {code, message} 返回结构，据此判断本次
// 操作在业务层面是否成功。若响应体不是该结构（如直接输出的非 JSON 内容），
// 返回 (0, "")。
func parseBizResult(respBody []byte) (int, string) {
	if len(respBody) == 0 {
		return 0, ""
	}
	var r struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(respBody, &r); err != nil {
		return 0, ""
	}
	return r.Code, r.Message
}

func loadAPIMeta() map[string]apiMeta {
	m := make(map[string]apiMeta)
	apis, err := repository.NewAPIRepo().ListAll(context.Background())
	if err != nil {
		app.Log.Warnw("operation log: load api meta failed", "err", err)
		return m
	}
	for _, a := range apis {
		m[a.Method+" "+a.Path] = apiMeta{module: a.Group, action: a.Description}
	}
	return m
}

// bodyLogWriter 包装 gin.ResponseWriter：把响应内容写给客户端的同时，
// 同步拷贝一份到内存 buffer（受 maxBodyCapture 上限约束），供请求结束后
// 做审计入库；由于只是转发，对业务处理器与客户端都完全透明。
type bodyLogWriter struct {
	gin.ResponseWriter
	body *bytes.Buffer
}

func (w *bodyLogWriter) Write(b []byte) (int, error) {
	w.capture(b)
	return w.ResponseWriter.Write(b)
}

func (w *bodyLogWriter) WriteString(s string) (int, error) {
	w.capture([]byte(s))
	return w.ResponseWriter.WriteString(s)
}

// capture 按剩余配额把字节写入缓存，配额耗尽后直接丢弃后续内容，防止内存无界增长。
func (w *bodyLogWriter) capture(b []byte) {
	remaining := maxBodyCapture + 1 - w.body.Len()
	if remaining <= 0 {
		return
	}
	if len(b) > remaining {
		b = b[:remaining]
	}
	w.body.Write(b)
}
