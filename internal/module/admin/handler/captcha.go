package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/pkg/captcha"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
)

// CaptchaHandler 提供登录图形验证码。验证码状态存 Redis（见 pkg/captcha），
// 因此多实例部署时任一实例发出的验证码都能被其它实例校验。
type CaptchaHandler struct{}

func NewCaptchaHandler() *CaptchaHandler {
	return &CaptchaHandler{}
}

// Get 生成一个登录验证码（公开接口，登录前调用）。
//
// 响应约定：
//   - 开启验证码：{"enabled": true, "captcha_id": "...", "image": "data:image/png;base64,..."}
//   - 关闭验证码：{"enabled": false}，此时登录请求无需携带验证码字段
//
// @Summary 获取登录图形验证码
// @Description 返回 captcha_id 与 image（data:image/png;base64,...）。关闭验证码时只返回 enabled=false。按 IP 限流。
// @Tags 认证
// @Produce json
// @Success 200 {object} response.Response
// @Router /admin/captcha [get]
func (h *CaptchaHandler) Get(c *gin.Context) {
	loginCfg := app.Cfg.Login
	if !loginCfg.CaptchaEnabled {
		response.OK(c, gin.H{"enabled": false})
		return
	}

	// 按 IP 限流，防止被刷：每次生成都要生成图片并写 Redis。
	if !cache.AllowRate("ratelimit:captcha:ip:"+c.ClientIP(), loginCfg.IPRateLimit, loginCfg.IPRateWindow()) {
		response.Fail(c, errcode.ErrTooManyRequests, "验证码获取过于频繁，请稍后再试")
		return
	}

	entry, err := captcha.Generate()
	if err != nil {
		app.Log.Errorw("generate captcha failed", "err", err)
		response.Fail(c, errcode.ErrServer, "生成验证码失败")
		return
	}
	response.OK(c, gin.H{
		"enabled":    true,
		"captcha_id": entry.ID,
		"image":      entry.Image,
	})
}
