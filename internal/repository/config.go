package repository

import (
	"context"

	"github.com/lrm-rx/plinth/internal/model"
)

// ConfigRepo 负责 sys_config 表（系统配置项）的数据访问。
type ConfigRepo struct {
	BaseRepo[model.SysConfig]
}

func NewConfigRepo() *ConfigRepo {
	return &ConfigRepo{BaseRepo[model.SysConfig]{tenantScoped: true}}
}

// GetByKey 按唯一键 key 获取配置；键不存在时返回 gorm.ErrRecordNotFound，
// 调用方可以用 errors.Is 判断后自行处理（如使用默认值）。
func (d *ConfigRepo) GetByKey(ctx context.Context, key string) (*model.SysConfig, error) {
	return d.GetOne(ctx, &QueryOptions{Where: map[string]interface{}{"key": key}})
}

// ListAll 返回全部配置，按 sort、id 排序，保证展示顺序稳定。
func (d *ConfigRepo) ListAll(ctx context.Context) ([]model.SysConfig, error) {
	return d.List(ctx, &QueryOptions{Order: []string{"sort ASC", "id ASC"}})
}

// ListPublic 只返回标记为 is_public 的配置，供无需登录的“启动引导”接口
// 读取基础配置使用。
func (d *ConfigRepo) ListPublic(ctx context.Context) ([]model.SysConfig, error) {
	return d.List(ctx, &QueryOptions{
		Where: map[string]interface{}{"is_public": true},
		Order: []string{"sort ASC", "id ASC"},
	})
}

// UpdateValue 只更新当前租户下 key 对应记录的 value 列。
// 使用 map 条件让 GORM 按当前数据库方言引用列名，避免 MySQL 反引号在 PostgreSQL 报错。
func (d *ConfigRepo) UpdateValue(ctx context.Context, key, value string) error {
	return d.scopedDB(ctx).Model(&model.SysConfig{}).
		Where(map[string]interface{}{"key": key}).Update("value", value).Error
}
