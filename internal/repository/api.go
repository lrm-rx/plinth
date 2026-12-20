package repository

import (
	"context"

	"github.com/lrm-rx/plinth/internal/model"
)

// APIRepo 负责 sys_api 表（接口/权限点）的数据访问。内嵌 BaseRepo[model.SysAPI]
// 后即可直接复用其针对 SysAPI 模型的通用 CRUD 方法。
type APIRepo struct {
	BaseRepo[model.SysAPI]
}

func NewAPIRepo() *APIRepo {
	return &APIRepo{}
}

// SysAPI 没有任何关联关系，因此 Create/GetByID/Delete/PageList 等通用方法无需重写，直接由 BaseRepo 提供。

// Update 用 Save 整行保存 api：Save 会按主键把所有字段都写回数据库（相当于 UPDATE 全列）。
func (d *APIRepo) Update(ctx context.Context, api *model.SysAPI) error {
	return dbFrom(ctx).Save(api).Error
}

// ListAll 返回全部 API，按 group、id 排序，用于下拉选择等全量展示场景。
// 注意：group 是 SQL 保留字，代码里用反引号写成 `group` 才能把它当作列名使用。
func (d *APIRepo) ListAll(ctx context.Context) ([]model.SysAPI, error) {
	var apis []model.SysAPI
	if err := dbFrom(ctx).Order("`group` ASC, id ASC").Find(&apis).Error; err != nil {
		return nil, err
	}
	return apis, nil
}
