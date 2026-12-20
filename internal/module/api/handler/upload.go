package handler

import (
	"errors"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/pkg/setting"
	"github.com/lrm-rx/plinth/internal/pkg/storage"
	"github.com/lrm-rx/plinth/internal/repository"
)

// 与上传体积限制相关的常量：配置里的 MaxSize 以 MB 为单位；
// multipart 编码会额外附带边界符等开销字节，限制请求体大小时需为其预留空间。
const (
	bytesPerMegabyte       int64 = 1024 * 1024
	multipartOverheadBytes int64 = 1024 * 1024
)

// fileUploader 抽象了“保存上传文件”的能力：处理器只面向该接口编程，
// 既方便在测试中替换实现，也让底层存储细节（本地磁盘 / 对象存储等）对上层透明。
type fileUploader interface {
	Save(file *multipart.FileHeader, folders ...string) (*storage.UploadedFile, error)
}

// UploadHandler 处理 multipart 文件上传：先做体积限制与基础校验，
// 再交给 uploader 完成存储，最后返回文件信息与资源访问域名。
type UploadHandler struct {
	uploader fileUploader
	// getResourceDomain 测试注入用：非 nil 时优先使用；
	// 为 nil 时按请求租户（tenant_code，默认平台）读取系统配置的资源域名。
	getResourceDomain func() string
	tenantRepo        *repository.TenantRepo
}

// UploadResult 是上传接口的响应结构体：内嵌存储返回的文件信息，并附加资源访问域名。
type UploadResult struct {
	*storage.UploadedFile
	ResourceDomain string `json:"resource_domain"`
}

// NewUploadHandler 由 fx 注入文件上传器与租户仓储（后者用于公开接口解析租户）。
func NewUploadHandler(uploader *storage.Local, tenantRepo *repository.TenantRepo) *UploadHandler {
	return &UploadHandler{
		uploader:   uploader,
		tenantRepo: tenantRepo,
	}
}

// currentResourceDomain 返回本次响应附带的资源域名（已做规整）：
// 测试注入的 getResourceDomain 优先；否则按请求租户读取系统配置
// site.resource_domain（无租户/未知租户回退平台租户）。
func (h *UploadHandler) currentResourceDomain(c *gin.Context) string {
	domain := ""
	if h.getResourceDomain != nil {
		domain = h.getResourceDomain()
	} else {
		domain = setting.GetString(resolveTenantContext(c, h.tenantRepo), setting.ResourceDomainKey)
	}
	return strings.TrimRight(strings.TrimSpace(domain), "/")
}

// @Summary 上传文件
// @Description multipart/form-data，文件字段名 file；按扩展名与内容探测的 MIME 双重校验，大小上限由 storage.max_size 控制。
// @Tags 公开
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "待上传文件"
// @Success 200 {object} response.Response
// @Router /api/upload [post]
func (h *UploadHandler) Upload(c *gin.Context) {
	// 公开上传按来源 IP 限流，避免匿名客户端无限写盘；未初始化缓存（纯单测）时跳过。
	if app.Cfg.Storage.RateLimit > 0 && app.Cfg.Storage.RateWindowSeconds > 0 && cache.GetStore() != nil {
		window := time.Duration(app.Cfg.Storage.RateWindowSeconds) * time.Second
		if !cache.AllowRate("ratelimit:upload:ip:"+c.ClientIP(), app.Cfg.Storage.RateLimit, window) {
			response.Fail(c, errcode.ErrTooManyRequests, "上传过于频繁，请稍后再试")
			return
		}
	}
	// 仅当配置了大小上限（> 0，单位 MB）时才限制请求体：
	// MaxBytesReader 会在读取超限时立刻返回错误，防止超大请求拖垮内存。
	if app.Cfg.Storage.MaxSize > 0 {
		maxBodyBytes := app.Cfg.Storage.MaxSize*bytesPerMegabyte + multipartOverheadBytes
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	}

	file, err := c.FormFile("file")
	if err != nil {
		// FormFile 出错时区分两类情况：请求体超过限制会得到 *http.MaxBytesError，
		// 其余情况则多半是表单里根本没有名为 file 的文件。
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			response.Fail(c, errcode.ErrParam, "文件大小超过限制")
			return
		}
		response.Fail(c, errcode.ErrParam, "请选择上传文件")
		return
	}

	// 防御性检查：存储服务未初始化（例如相关配置缺失）时直接报错，避免空指针调用。
	if h.uploader == nil {
		response.Fail(c, errcode.ErrServer, "文件存储服务未初始化")
		return
	}

	result, err := h.uploader.Save(file, c.PostForm("folder"))
	// storage 层通过哨兵错误（sentinel error）表达具体失败原因，
	// 这里用 errors.Is 逐一映射为面向用户的提示；未知错误记日志后返回通用失败。
	switch {
	case err == nil:
		response.OK(c, &UploadResult{
			UploadedFile:   result,
			ResourceDomain: h.currentResourceDomain(c),
		})
	case errors.Is(err, storage.ErrEmptyFile):
		response.Fail(c, errcode.ErrParam, "上传文件不能为空")
	case errors.Is(err, storage.ErrFileTooLarge):
		response.Fail(c, errcode.ErrParam, "文件大小超过限制")
	case errors.Is(err, storage.ErrInvalidFileType):
		response.Fail(c, errcode.ErrParam, "不支持的文件类型")
	case errors.Is(err, storage.ErrInvalidFolder):
		response.Fail(c, errcode.ErrParam, "文件夹名称不合法")
	default:
		if app.Log != nil {
			app.Log.Errorw("upload file failed", "err", err)
		}
		response.Fail(c, errcode.ErrServer, "文件上传失败")
	}
}
