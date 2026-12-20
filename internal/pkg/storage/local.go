// Package storage 提供本地上传文件的存储实现：随机文件名、日期目录、
// 双重大小校验、MIME 内容嗅探与目录穿越防护（详见 local.go）。
package storage

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// 以下哨兵错误（sentinel error）用于区分上传失败的具体原因，调用方可配合 errors.Is 精确判断。
var (
	ErrEmptyFile       = errors.New("upload file is required")
	ErrFileTooLarge    = errors.New("upload file exceeds size limit")
	ErrInvalidFileType = errors.New("upload file type is not allowed")
	ErrInvalidFolder   = errors.New("upload folder is invalid")
)

// folderSegmentPattern 限定目录的每一段只能由字母、数字、下划线、连字符组成，
// 从源头拦截 “../”、绝对路径、空格等目录穿越或非法写法。
var folderSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// extensionPattern 校验扩展名格式（如 .jpg）：点号后跟 1~10 位字母或数字。
var extensionPattern = regexp.MustCompile(`^\.[A-Za-z0-9]{1,10}$`)

// LocalConfig 是本地存储的构造配置：Directory 为存储根目录，PublicURL 为对外访问的基础 URL，
// MaxBytes 限制单个文件的最大字节数，AllowedTypes 是“扩展名 → MIME 类型”白名单。
type LocalConfig struct {
	Directory    string
	PublicURL    string
	MaxBytes     int64
	AllowedTypes map[string]string
}

// UploadedFile 是一次成功上传的返回结果：OriginalName 为用户原始文件名，FileName 为落盘随机文件名，
// RelativePath 为相对存储根目录的路径（/ 分隔），URL 为可访问地址，Size 为实际大小，ContentType 为嗅探出的媒体类型。
type UploadedFile struct {
	OriginalName string `json:"original_name"`
	FileName     string `json:"file_name"`
	RelativePath string `json:"path"`
	URL          string `json:"url"`
	Size         int64  `json:"size"`
	ContentType  string `json:"content_type"`
}

// Local 是基于本地磁盘的文件存储实现。now 是一个可注入的时钟函数，
// 用于生成默认日期目录，测试中可以替换为固定时间。
type Local struct {
	directory    string
	publicURL    string
	maxBytes     int64
	allowedTypes map[string]string
	now          func() time.Time
}

func NewLocal(cfg LocalConfig) (*Local, error) {
	if strings.TrimSpace(cfg.Directory) == "" {
		return nil, errors.New("storage directory is required")
	}
	if cfg.MaxBytes <= 0 {
		return nil, errors.New("storage max bytes must be greater than zero")
	}

	allowedTypes := make(map[string]string, len(cfg.AllowedTypes))
	for extension, contentType := range cfg.AllowedTypes {
		// 扩展名统一转小写、去掉首尾空白，并补上 “.” 前缀，保证 “jpg” 与 “.JPG” 等价。
		extension = strings.ToLower(strings.TrimSpace(extension))
		if !strings.HasPrefix(extension, ".") {
			extension = "." + extension
		}
		if !extensionPattern.MatchString(extension) {
			return nil, fmt.Errorf("invalid allowed file extension %q", extension)
		}

		// 解析 MIME 类型并剥离参数（如 charset），只保留基础媒体类型，便于后续与嗅探结果比对。
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil {
			return nil, fmt.Errorf("invalid allowed MIME type %q: %w", contentType, err)
		}
		allowedTypes[extension] = strings.ToLower(mediaType)
	}
	if len(allowedTypes) == 0 {
		return nil, errors.New("storage allowed types must not be empty")
	}

	directory, err := filepath.Abs(cfg.Directory)
	if err != nil {
		return nil, fmt.Errorf("resolve storage directory: %w", err)
	}
	// 根目录不存在则递归创建，权限 0755（属主可读写执行，其它用户只读执行）。
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}

	// PublicURL 去掉尾部斜杠再保存：URL 统一按 “publicURL + / + 相对路径” 拼接，避免双斜杠。
	return &Local{
		directory:    directory,
		publicURL:    strings.TrimRight(cfg.PublicURL, "/"),
		maxBytes:     cfg.MaxBytes,
		allowedTypes: allowedTypes,
		now:          time.Now,
	}, nil
}

// Save 把 multipart 上传文件保存到可选目录 folder 下（最多只接受一个目录参数）。
// 未指定目录时，默认按应用 time.Local 的当前日期生成 YYYY/MM/DD 目录。
func (s *Local) Save(file *multipart.FileHeader, folders ...string) (*UploadedFile, error) {
	if file == nil {
		return nil, ErrEmptyFile
	}
	// file.Size 来自 multipart 头（客户端声明）。这里先做一次快速拒绝，
	// 后面写入时还会按“实际写入字节数”再校验一次（见下方 LimitReader），双重防线。
	if file.Size > s.maxBytes {
		return nil, ErrFileTooLarge
	}
	if len(folders) > 1 {
		return nil, ErrInvalidFolder
	}

	folder := ""
	if len(folders) == 1 {
		folder = folders[0]
	}
	relativeFolder, err := s.resolveFolder(folder)
	if err != nil {
		return nil, err
	}

	// 先按扩展名过滤：取原文件名后缀（转小写）在白名单中查找允许的 MIME 类型。
	extension := strings.ToLower(filepath.Ext(file.Filename))
	expectedContentType, allowed := s.allowedTypes[extension]
	if !allowed {
		return nil, fmt.Errorf("%w: extension %q", ErrInvalidFileType, extension)
	}

	source, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("open upload file: %w", err)
	}
	defer func() { _ = source.Close() }()

	// 先读文件开头最多 512 字节：http.DetectContentType 只需前 512 字节即可按“魔数”判断类型。
	header := make([]byte, 512)
	headerSize, err := io.ReadFull(source, header)
	// ReadFull 在文件不足 512 字节时会返回 EOF / ErrUnexpectedEOF，这两种情况不算错误。
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("read upload file header: %w", err)
	}
	if headerSize == 0 {
		return nil, ErrEmptyFile
	}

	// 嗅探真实内容类型，不信任客户端声明的 Content-Type：可拦截“后缀正常、内容实为脚本/HTML”的伪装上传。
	detectedContentType := http.DetectContentType(header[:headerSize])
	mediaType, _, err := mime.ParseMediaType(detectedContentType)
	// 真实类型必须与扩展名对应的预期类型一致，否则拒绝。
	if err != nil || !strings.EqualFold(mediaType, expectedContentType) {
		return nil, fmt.Errorf(
			"%w: extension %q does not match content type %q",
			ErrInvalidFileType,
			extension,
			detectedContentType,
		)
	}

	// relativeFolder 已经过 resolveFolder 校验，可安全拼接到根目录下；
	// FromSlash 把其中的 “/” 转为当前操作系统的路径分隔符（Windows 为 “\”）。
	targetDirectory := filepath.Join(s.directory, filepath.FromSlash(relativeFolder))
	if err := os.MkdirAll(targetDirectory, 0o755); err != nil {
		return nil, fmt.Errorf("create upload folder: %w", err)
	}

	// 用随机文件名落盘而非用户原始文件名：既避开特殊字符/路径注入，也防止文件名被猜测。
	randomName, err := randomFileName(extension)
	if err != nil {
		return nil, err
	}

	// 先写入临时文件（前缀 “.upload-” 的隐藏文件），全部成功后再重命名为最终文件；
	// 任何一步失败时，defer 会负责删除临时文件，目录里不会残留半截上传。
	tempFile, err := os.CreateTemp(targetDirectory, ".upload-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary upload file: %w", err)
	}
	tempName := tempFile.Name()
	defer func() { _ = os.Remove(tempName) }()

	// 嗅探时读出的那部分字节要拼回流，否则文件开头会缺失。
	// LimitReader 最多放行 maxBytes+1 字节：一旦实际写入超过上限即按超大文件拒绝，
	// 可防止“头里声明很小、实际内容很大”的绕过（与前面的 file.Size 检查互为补充）。
	content := io.MultiReader(bytes.NewReader(header[:headerSize]), source)
	written, copyErr := io.Copy(tempFile, io.LimitReader(content, s.maxBytes+1))
	closeErr := tempFile.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("write upload file: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close upload file: %w", closeErr)
	}
	if written > s.maxBytes {
		return nil, ErrFileTooLarge
	}

	if err := os.Chmod(tempName, 0o644); err != nil {
		return nil, fmt.Errorf("set upload file permissions: %w", err)
	}

	targetPath := filepath.Join(targetDirectory, randomName)
	// 重命名在同一目录内进行，属原子操作；失败时临时文件仍会被上面的 defer 清理。
	if err := os.Rename(tempName, targetPath); err != nil {
		return nil, fmt.Errorf("save upload file: %w", err)
	}

	relativePath := path.Join(relativeFolder, randomName)
	return &UploadedFile{
		OriginalName: file.Filename,
		FileName:     randomName,
		RelativePath: relativePath,
		URL:          s.publicURL + "/" + relativePath,
		Size:         written,
		ContentType:  mediaType,
	}, nil
}

// resolveFolder 校验并规范化上传目录参数，返回相对路径（统一用 “/” 分隔）。
// 目录穿越（../、绝对路径、盘符、连续斜杠等）在此被逐层拦截，
// 保证最终写入路径始终位于存储根目录之内。
func (s *Local) resolveFolder(folder string) (string, error) {
	if strings.TrimSpace(folder) == "" {
		// “2006/01/02” 是 Go 的时间格式化参考布局（不是字面量日期），这里表示 YYYY/MM/DD。
		return s.now().Format("2006/01/02"), nil
	}

	// 反斜杠统一转成正斜杠，防止 Windows 写法（如 ..\secret）绕过检查。
	normalized := strings.ReplaceAll(strings.TrimSpace(folder), `\`, "/")
	// 以 “/” 开头的是绝对路径，直接拒绝。
	if strings.HasPrefix(normalized, "/") {
		return "", ErrInvalidFolder
	}
	normalized = strings.Trim(normalized, "/")
	// path.Clean 会把 “../”、连续斜杠等规整为规范形式；清洗前后不一致即视为非法目录。
	if normalized == "" || path.Clean(normalized) != normalized {
		return "", ErrInvalidFolder
	}

	// 逐段校验：每段目录名只允许字母、数字、下划线、连字符。
	for _, segment := range strings.Split(normalized, "/") {
		if !folderSegmentPattern.MatchString(segment) {
			return "", ErrInvalidFolder
		}
	}
	return normalized, nil
}

// randomFileName 用加密安全随机数生成 32 位十六进制文件名（16 字节 = 128 bit 熵）并保留扩展名。
func randomFileName(extension string) (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate upload file name: %w", err)
	}
	return hex.EncodeToString(value[:]) + extension, nil
}
