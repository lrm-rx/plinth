package middleware

import (
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
)

// Cors 是 CORS（跨域资源共享）中间件：允许配置指定来源/方法/请求头的浏览器跨域
// 请求通过，并自动处理浏览器的预检请求（OPTIONS，浏览器先询问服务端允许哪些
// 跨域行为，服务端据此返回对应响应头）。MaxAge 让浏览器把预检结果缓存 12 小时，
// 可明显减少重复发送 OPTIONS。该中间件通常注册在最外层，先于鉴权等业务中间件执行。
func Cors() gin.HandlerFunc {

	// 允许来源来自配置文件；若配置为空列表则兜底为 "*"（允许任意来源的跨域请求）。
	// 生产环境如需限制跨域来源，必须在配置中显式填写白名单。
	origins := app.Cfg.Server.AllowOrigins
	if len(origins) == 0 {
		origins = []string{"*"}
	}
	return cors.New(cors.Config{
		AllowOrigins:  origins,
		AllowMethods:  []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Authorization", "Accept", "X-Tenant-Code", "X-Refresh-Token"},
		ExposeHeaders: []string{"Content-Length"},
		MaxAge:        12 * time.Hour,
	})
}
