package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/setting"
	"github.com/lrm-rx/plinth/internal/repository"
	"gorm.io/gorm"
)

// ConfigService 负责系统配置的读写与缓存同步：配置持久化到数据库，
// 写操作成功后把变更同步进 setting 包的内存缓存，业务代码读取时无需每次查库。
type ConfigService struct {
	repo *repository.ConfigRepo
}

// NewConfigService 由 fx 注入系统配置仓储。
func NewConfigService(repo *repository.ConfigRepo) *ConfigService {
	return &ConfigService{repo: repo}
}

// allowedConfigTypes 是配置项允许使用的类型白名单，前端据此渲染对应的编辑控件。
var allowedConfigTypes = map[string]bool{
	"string": true, "int": true, "float": true,
	"bool": true, "text": true, "json": true, "select": true,
}

// validateConfigDef 校验配置定义：类型必须是白名单内的受支持类型；
// select 类型还要求 options 是非空 JSON 数组——避免非法定义进入数据库/管理界面。
func validateConfigDef(typ, options string) error {
	if !allowedConfigTypes[typ] {
		return fmt.Errorf("不支持的配置类型: %s", typ)
	}
	if typ == "select" {
		if strings.TrimSpace(options) == "" {
			return errors.New("select 类型必须提供选项(options)")
		}
		var arr []json.RawMessage
		if err := json.Unmarshal([]byte(options), &arr); err != nil {
			return errors.New("options 必须是 JSON 数组")
		}
		if len(arr) == 0 {
			return errors.New("select 选项不能为空")
		}
	}
	return nil
}

func (s *ConfigService) List(ctx context.Context, group string) ([]model.SysConfig, error) {
	q := &repository.QueryOptions{Order: []string{"sort ASC", "id ASC"}}
	if group != "" {
		q.Where = map[string]interface{}{"group": group}
	}
	return s.repo.List(ctx, q)
}

type ConfigItem struct {
	Key   string `json:"key" binding:"required"`
	Value string `json:"value"`
}

// BatchUpdate 在同一个事务里批量写入配置值，提交后整体重新同步缓存，保证读取方立即生效。
func (s *ConfigService) BatchUpdate(ctx context.Context, items []ConfigItem) error {
	if len(items) == 0 {
		return nil
	}
	if err := repository.Transaction(ctx, func(ctx context.Context) error {
		for _, it := range items {
			if err := s.repo.UpdateValue(ctx, it.Key, it.Value); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return setting.RefreshAll(ctx)
}

type CreateConfigRequest struct {
	Group    string `json:"group"`
	Key      string `json:"key" binding:"required"`
	Name     string `json:"name" binding:"required"`
	Value    string `json:"value"`
	Type     string `json:"type"`
	Options  string `json:"options"`
	IsPublic bool   `json:"is_public"`
	Remark   string `json:"remark"`
	Sort     int    `json:"sort"`
}

func (s *ConfigService) Create(ctx context.Context, req *CreateConfigRequest) error {
	typ := req.Type
	if typ == "" {
		typ = "string"
	}
	if err := validateConfigDef(typ, req.Options); err != nil {
		return err
	}
	exists, err := s.repo.Exists(ctx, &repository.QueryOptions{
		Where: map[string]interface{}{"key": req.Key},
	})
	if err != nil {
		return err
	}
	if exists {
		return errors.New("配置键已存在")
	}
	c := &model.SysConfig{
		Group: req.Group, Key: req.Key, Name: req.Name, Value: req.Value,
		Type: typ, Options: req.Options, IsPublic: req.IsPublic,
		Remark: req.Remark, Sort: req.Sort, Editable: true, Builtin: false,
	}
	if err := s.repo.Create(ctx, c); err != nil {
		// 并发创建同 key 时由 (tenant_id, key) 唯一索引兜底，映射成友好错误
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return errors.New("配置键已存在")
		}
		return err
	}
	_ = setting.RefreshKey(ctx, req.Key)
	return nil
}

type UpdateConfigRequest struct {
	Group    string `json:"group"`
	Name     string `json:"name" binding:"required"`
	Value    string `json:"value"`
	Type     string `json:"type"`
	Options  string `json:"options"`
	IsPublic bool   `json:"is_public"`
	Remark   string `json:"remark"`
	Sort     int    `json:"sort"`
}

// Update 修改配置的元信息与值（key 不可变），保存成功后刷新该 key 的缓存。
func (s *ConfigService) Update(ctx context.Context, id uint, req *UpdateConfigRequest) error {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "配置不存在")
	}
	typ := req.Type
	if typ == "" {
		typ = "string"
	}
	if err := validateConfigDef(typ, req.Options); err != nil {
		return err
	}
	c.Group = req.Group
	c.Name = req.Name
	c.Value = req.Value
	c.Type = typ
	c.Options = req.Options
	c.IsPublic = req.IsPublic
	c.Remark = req.Remark
	c.Sort = req.Sort
	if err := s.repo.Update(ctx, c, "Group", "Name", "Value", "Type", "Options", "IsPublic", "Remark", "Sort"); err != nil {
		return err
	}
	_ = setting.RefreshKey(ctx, c.Key)
	return nil
}

func (s *ConfigService) Delete(ctx context.Context, id uint) error {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "配置不存在")
	}
	if c.Builtin {
		return errors.New("内置配置不可删除")
	}
	// 这里用硬删除：配置是引用型数据，若软删除，唯一键仍被占用，
	// 之后将无法再创建同 key 的配置。
	if err := s.repo.HardDelete(ctx, id); err != nil {
		return err
	}
	_ = setting.RefreshKey(ctx, c.Key) // 删除缓存中对应字段，避免内存里残留已删除的配置
	return nil
}

// Refresh 重新同步配置缓存：传入 key 只刷新该键，否则全量刷新。
func (s *ConfigService) Refresh(ctx context.Context, key string) error {
	if key != "" {
		return setting.RefreshKey(ctx, key)
	}
	return setting.RefreshAll(ctx)
}
