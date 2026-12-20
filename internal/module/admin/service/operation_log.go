package service

import (
	"context"
	"time"

	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

// OperationLogService 封装操作日志的查询与清理。
// 日志的写入由请求链路中的 OperationLog 中间件完成，本服务只负责读取与维护。
type OperationLogService struct {
	repo *repository.OperationLogRepo
}

// NewOperationLogService 由 fx 注入操作日志仓储。
func NewOperationLogService(repo *repository.OperationLogRepo) *OperationLogService {
	return &OperationLogService{repo: repo}
}

// ListOperationLogRequest 承载操作日志列表的查询条件（由 Handler 从 query 参数收集）。
type ListOperationLogRequest struct {
	Username  string
	Module    string
	ClientIP  string
	Success   *bool
	Keyword   string
	StartTime string
	EndTime   string
}

// List 把请求中的过滤条件组装成 QueryOptions，交给 BaseRepo.PageList 做分页查询。
// 等值过滤（用户名/模块/IP/是否成功）放进 Where；
// 时间范围与关键字 OR 这类 Where/Search 表达不了的组合放进 Conds。
func (s *OperationLogService) List(ctx context.Context, page, pageSize int, req *ListOperationLogRequest) ([]model.SysOperationLog, int64, error) {
	q := &repository.QueryOptions{
		Where: map[string]interface{}{},
		Order: []string{"id DESC"},
	}
	if req.Username != "" {
		q.Where["username"] = req.Username
	}
	if req.Module != "" {
		q.Where["module"] = req.Module
	}
	if req.ClientIP != "" {
		q.Where["client_ip"] = req.ClientIP
	}
	if req.Success != nil {
		q.Where["success"] = *req.Success
	}
	if start := parseTimeRange(req.StartTime); !start.IsZero() {
		q.Conds = append(q.Conds, repository.Cond{Query: "created_at >= ?", Args: []interface{}{start}})
	}
	if end := parseTimeRange(req.EndTime); !end.IsZero() {
		q.Conds = append(q.Conds, repository.Cond{Query: "created_at <= ?", Args: []interface{}{end}})
	}
	if req.Keyword != "" {
		kw := "%" + req.Keyword + "%"
		q.Conds = append(q.Conds, repository.Cond{Query: "action LIKE ? OR path LIKE ?", Args: []interface{}{kw, kw}})
	}
	return s.repo.PageList(ctx, page, pageSize, q)
}

func (s *OperationLogService) GetByID(ctx context.Context, id uint) (*model.SysOperationLog, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *OperationLogService) Delete(ctx context.Context, id uint) error {
	return s.repo.Delete(ctx, id)
}

func (s *OperationLogService) Clear(ctx context.Context) error {
	return s.repo.Clear(ctx)
}

// parseTimeRange 按本地时区把输入解析成时间，支持 "2006-01-02 15:04:05" 与 "2006-01-02" 两种格式；
// 输入为空或非法时返回零值时间，上层据此跳过该时间过滤条件。
func parseTimeRange(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}
