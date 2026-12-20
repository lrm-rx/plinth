package service

import (
	"context"

	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
	"gorm.io/gorm/clause"
)

// APIService 是"接口管理"的业务层：把 Handler 传来的请求参数翻译成对 Repository 的调用。
// 本服务较薄（参数 → 模型 → 透传仓库），复杂的授权联动逻辑在 menu/role 服务中实现。
type APIService struct {
	apiRepo *repository.APIRepo
}

// NewAPIService 由 fx 注入接口仓储；依赖由各模块统一装配，服务不再自行 new。
func NewAPIService(apiRepo *repository.APIRepo) *APIService {
	return &APIService{apiRepo: apiRepo}
}

type CreateAPIRequest struct {
	Path        string `json:"path" binding:"required"`
	Method      string `json:"method" binding:"required"`
	Group       string `json:"group"`
	Description string `json:"description"`
}

type UpdateAPIRequest struct {
	Path        string `json:"path"`
	Method      string `json:"method"`
	Group       string `json:"group"`
	Description string `json:"description"`
}

// Create 登记一个新接口；接口以"路径+方法"标识，可被菜单绑定后生成 Casbin 策略。
func (s *APIService) Create(ctx context.Context, req *CreateAPIRequest) error {
	if err := requirePlatformOperator(ctx); err != nil {
		return err
	}
	api := &model.SysAPI{
		Path:        req.Path,
		Method:      req.Method,
		Group:       req.Group,
		Description: req.Description,
	}
	return s.apiRepo.Create(ctx, api)
}

func (s *APIService) GetByID(ctx context.Context, id uint) (*model.SysAPI, error) {
	return s.apiRepo.GetByID(ctx, id)
}

func (s *APIService) Update(ctx context.Context, id uint, req *UpdateAPIRequest) error {
	if err := requirePlatformOperator(ctx); err != nil {
		return err
	}
	api, err := s.apiRepo.GetByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "API 不存在")
	}
	if req.Path != "" {
		api.Path = req.Path
	}
	if req.Method != "" {
		api.Method = req.Method
	}
	if req.Group != "" {
		api.Group = req.Group
	}
	if req.Description != "" {
		api.Description = req.Description
	}
	return s.apiRepo.Update(ctx, api)
}

func (s *APIService) Delete(ctx context.Context, id uint) error {
	if err := requirePlatformOperator(ctx); err != nil {
		return err
	}
	return s.apiRepo.Delete(ctx, id)
}

// List 分页查询接口，按分组、id 升序返回，便于管理界面分组展示。
func (s *APIService) List(ctx context.Context, page, pageSize int) ([]model.SysAPI, int64, error) {
	return s.apiRepo.PageList(ctx, page, pageSize, &repository.QueryOptions{
		OrderClauses: []clause.Expression{
			clause.OrderBy{Columns: []clause.OrderByColumn{
				{Column: clause.Column{Name: "group"}},
				{Column: clause.Column{Name: "id"}},
			}},
		},
	})
}

func (s *APIService) ListAll(ctx context.Context) ([]model.SysAPI, error) {
	return s.apiRepo.ListAll(ctx)
}
