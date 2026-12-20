package app

import (
	"fmt"

	"github.com/lrm-rx/plinth/internal/pkg/storage"
)

// 配置里的 max_size 以 MB 为单位（默认 10），这里换算成字节再传给存储层。
const bytesPerMegabyte int64 = 1024 * 1024

// Uploader 是全局的本地磁盘文件上传器，业务层通过它读写上传文件。
var Uploader *storage.Local

// NewUploader 创建本地磁盘上传器并回填全局 Uploader 句柄。
func NewUploader() (*storage.Local, error) {
	uploader, err := storage.NewLocal(storage.LocalConfig{
		Directory:    Cfg.Storage.Directory,
		PublicURL:    Cfg.Storage.PublicURL,
		MaxBytes:     Cfg.Storage.MaxSize * bytesPerMegabyte,
		AllowedTypes: Cfg.Storage.AllowedTypes,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize local storage: %w", err)
	}
	Uploader = uploader
	return uploader, nil
}
