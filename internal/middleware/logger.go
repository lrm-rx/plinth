package middleware

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
)

// Logger 是请求访问日志中间件，为每个请求记录一条结构化日志。
// 实现要点：请求进来先记录开始时间并调用 c.Next() 放行给后续中间件与业务处理器，
// 等它们全部执行完、响应即将返回时，再采集耗时/状态码/客户端 IP 等指标——
// 因此日志反映的是整个请求链路处理完成后的最终结果；query 单独记录，便于区分
// 同一路径下携带不同查询参数的请求。
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		c.Next()

		// 执行到这里，说明后续中间件与业务处理器已处理完毕，开始采集最终结果。
		latency := time.Since(start)
		status := c.Writer.Status()
		clientIP := c.ClientIP()
		method := c.Request.Method

		app.Log.Infow("request",
			"status", status,
			"method", method,
			"path", path,
			"query", query,
			"ip", clientIP,
			"latency", latency.String(),
			"errors", c.Errors.ByType(gin.ErrorTypePrivate).String(),
		)
	}
}
