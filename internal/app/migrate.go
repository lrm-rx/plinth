package app

import (
	"errors"
	"fmt"

	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
	"gorm.io/gorm"
)

// AutoMigrate 依据模型定义创建或更新全部表结构（GORM 只会增补缺失的列/索引，不会删除已有列）。
// 迁移完成后会清理多租户改造前的“全局唯一”单列索引（详见 dropLegacyUniqueIndexes）。
func AutoMigrate() error {
	if err := DB.AutoMigrate(
		&model.SysTenant{},
		&model.SysUser{},
		&model.SysRole{},
		&model.SysMenu{},
		&model.SysAPI{},
		&model.SysConfig{},
		&model.SysOperationLog{},
	); err != nil {
		return err
	}
	if err := dropLegacyUniqueIndexes(); err != nil {
		return err
	}
	return backfillMenuTemplateIDs()
}

// dropLegacyUniqueIndexes 删除多租户改造前建立的“全局唯一”单列索引：
// 用户名 / 角色编码 / 配置键的唯一性现已改由 (tenant_id, xxx) 组合唯一索引表达，
// 若不删除旧索引，即使带了不同租户，跨租户的同名数据仍会写入失败。
func dropLegacyUniqueIndexes() error {
	m := DB.Migrator()
	legacy := []struct {
		dst  interface{}
		name string
	}{
		{&model.SysUser{}, "idx_sys_user_username"},
		{&model.SysRole{}, "idx_sys_role_code"},
		{&model.SysConfig{}, "idx_sys_config_key"},
	}
	for _, l := range legacy {
		if m.HasIndex(l.dst, l.name) {
			if err := m.DropIndex(l.dst, l.name); err != nil {
				return fmt.Errorf("drop legacy unique index %s: %w", l.name, err)
			}
			Log.Infof("dropped legacy unique index %s", l.name)
		}
	}
	return nil
}

// backfillMenuTemplateIDs 为存量租户菜单回填 template_id（多租户模板映射功能启用前
// 克隆的菜单没有来源标记）：按“名称|类型|路径|权限标识”在平台模板菜单中匹配；
// 平台模板中同特征唯一时直接回填，匹配不到（租户自定义菜单）保持 0。
// 幂等：只处理 tenant_id>0 且 template_id=0 的行。
func backfillMenuTemplateIDs() error {
	var templates []model.SysMenu
	if err := DB.Where("tenant_id = ?", model.PlatformTenantID).Find(&templates).Error; err != nil {
		return err
	}
	byKey := make(map[string]uint, len(templates))
	for i := range templates {
		t := &templates[i]
		key := fmt.Sprintf("%s|%d|%s|%s", t.Name, t.Type, t.Path, t.Permission)
		if _, ok := byKey[key]; !ok {
			byKey[key] = t.ID
		}
	}

	var orphans []model.SysMenu
	if err := DB.Where("tenant_id > ? AND template_id = 0", model.PlatformTenantID).Find(&orphans).Error; err != nil {
		return err
	}
	updated, unmatched := 0, 0
	for i := range orphans {
		o := &orphans[i]
		key := fmt.Sprintf("%s|%d|%s|%s", o.Name, o.Type, o.Path, o.Permission)
		tid, ok := byKey[key]
		if !ok {
			unmatched++
			continue
		}
		if err := DB.Model(&model.SysMenu{}).Where("id = ?", o.ID).Update("template_id", tid).Error; err != nil {
			return err
		}
		updated++
	}
	Log.Infof("menu template_id backfill: updated=%d unmatched=%d", updated, unmatched)
	return nil
}

// SeedData 写入默认的超级管理员与完整的 RBAC 权限树——所有内置
// 菜单与 API（用户 / 角色 / 菜单 / API 管理、操作日志、系统配置）——
// 并把它们全部授权给 admin 角色。
//
// 这是一次性的“全新安装”种子逻辑：若 admin 角色已存在就直接返回，
// 因此可以安全地在每次启动时调用。运行时配置的“值”（如 site.name）
// 由 setting.Init 依据默认值注册表单独写入，该注册表也提供这些配置项的
// 兜底默认值。
func SeedData() error {
	// 1) 确保平台租户行存在（ID 固定为 0，编码 platform）。
	//    平台超级管理员、租户管理菜单模板等平台级数据都挂在它名下。
	var platformCount int64
	if err := DB.Model(&model.SysTenant{}).Where("id = ?", model.PlatformTenantID).Count(&platformCount).Error; err != nil {
		return err
	}
	if platformCount == 0 {
		// 注意：MySQL 自增主键下，插入显式 id=0 会被当作“未设置”而自动分配新 ID，
		// 因此这里先让数据库分配 ID，再把主键回写为约定的 0——
		// 保证平台租户的 ID 与各业务表 tenant_id=0（平台）的含义一致。
		platform := &model.SysTenant{
			Code:   model.PlatformTenantCode,
			Name:   "平台",
			Status: 1,
			Remark: "平台内置租户，用于平台超级管理员与全局数据",
		}
		if err := DB.Create(platform).Error; err != nil {
			return err
		}
		if platform.ID != model.PlatformTenantID {
			if err := DB.Model(&model.SysTenant{}).
				Where("id = ?", platform.ID).
				UpdateColumn("id", model.PlatformTenantID).Error; err != nil {
				return err
			}
		}
	}

	// 2) 平台租户下若已存在超管角色（code=admin）则视为已初始化过，
	//    只需幂等补充“平台专属”的新增菜单/API（升级既有安装的场景）。
	var count int64
	DB.Model(&model.SysRole{}).
		Where("tenant_id = ? AND code = ?", model.PlatformTenantID, "admin").
		Count(&count)
	if count > 0 {
		if err := SeedPlatformExtras(); err != nil {
			return err
		}
		return syncPostgresSequences()
	}

	Log.Info("seeding initial data...")

	if err := DB.Transaction(func(tx *gorm.DB) error {
		apis := defaultAPIs()
		for i := range apis {
			if err := tx.Create(&apis[i]).Error; err != nil {
				return err
			}
		}

		adminRole := &model.SysRole{
			TenantID: model.PlatformTenantID,
			Name:     "超级管理员",
			Code:     "admin",
			Sort:     0,
			Status:   1,
			Remark:   "超级管理员，拥有所有权限",
		}
		if err := tx.Create(adminRole).Error; err != nil {
			return err
		}

		hashed, err := utils.HashPassword("admin123")
		if err != nil {
			return err
		}
		adminUser := &model.SysUser{
			TenantID: model.PlatformTenantID,
			Username: "admin",
			Password: hashed,
			Nickname: "管理员",
			Status:   1,
			Roles:    []model.SysRole{*adminRole},
		}
		if err := tx.Create(adminUser).Error; err != nil {
			return err
		}

		menus := defaultMenus(apis)
		for i := range menus {
			menus[i].TenantID = model.PlatformTenantID
			if err := tx.Create(&menus[i]).Error; err != nil {
				return err
			}
		}

		// 将全部内置菜单授权给超级管理员角色（Replace 会先清空旧关联再写入新关联）。
		if err := tx.Model(adminRole).Association("Menus").Replace(menus); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return err
	}

	Log.Warn("已创建默认管理员 admin/admin123（平台租户），请登录后立即修改密码")
	Log.Info("seed data completed")
	if err := syncPostgresSequences(); err != nil {
		return fmt.Errorf("sync postgres sequences: %w", err)
	}
	return nil
}

// defaultAPIs 返回全部内置 API 记录。ID 采用显式、固定的编号，
// 便于后面的菜单按下标引用（apis[id-1] 即 ID 为 id 的 API）。
func defaultAPIs() []model.SysAPI {
	return []model.SysAPI{
		// 用户管理 (1-5)
		{ID: 1, Path: "/admin/users", Method: "GET", Group: "用户管理", Description: "用户列表"},
		{ID: 2, Path: "/admin/users", Method: "POST", Group: "用户管理", Description: "创建用户"},
		{ID: 3, Path: "/admin/users/:id", Method: "GET", Group: "用户管理", Description: "用户详情"},
		{ID: 4, Path: "/admin/users/:id", Method: "PUT", Group: "用户管理", Description: "更新用户"},
		{ID: 5, Path: "/admin/users/:id", Method: "DELETE", Group: "用户管理", Description: "删除用户"},
		// 角色管理 (6-11)
		{ID: 6, Path: "/admin/roles", Method: "GET", Group: "角色管理", Description: "角色列表"},
		{ID: 7, Path: "/admin/roles", Method: "POST", Group: "角色管理", Description: "创建角色"},
		{ID: 8, Path: "/admin/roles/:id", Method: "GET", Group: "角色管理", Description: "角色详情"},
		{ID: 9, Path: "/admin/roles/:id", Method: "PUT", Group: "角色管理", Description: "更新角色"},
		{ID: 10, Path: "/admin/roles/:id", Method: "DELETE", Group: "角色管理", Description: "删除角色"},
		{ID: 11, Path: "/admin/roles/:id/menus", Method: "PUT", Group: "角色管理", Description: "分配菜单"},
		// 菜单管理 (12-15)
		{ID: 12, Path: "/admin/menus", Method: "POST", Group: "菜单管理", Description: "创建菜单"},
		{ID: 13, Path: "/admin/menus/:id", Method: "GET", Group: "菜单管理", Description: "菜单详情"},
		{ID: 14, Path: "/admin/menus/:id", Method: "PUT", Group: "菜单管理", Description: "更新菜单"},
		{ID: 15, Path: "/admin/menus/:id", Method: "DELETE", Group: "菜单管理", Description: "删除菜单"},
		// API管理 (16-19)
		{ID: 16, Path: "/admin/apis", Method: "GET", Group: "API管理", Description: "API列表"},
		{ID: 17, Path: "/admin/apis", Method: "POST", Group: "API管理", Description: "创建API"},
		{ID: 18, Path: "/admin/apis/:id", Method: "PUT", Group: "API管理", Description: "更新API"},
		{ID: 19, Path: "/admin/apis/:id", Method: "DELETE", Group: "API管理", Description: "删除API"},
		// 系统配置 (20-25)
		{ID: 20, Path: "/admin/configs", Method: "GET", Group: "系统配置", Description: "配置列表"},
		{ID: 21, Path: "/admin/configs", Method: "POST", Group: "系统配置", Description: "新增配置"},
		{ID: 22, Path: "/admin/configs", Method: "PUT", Group: "系统配置", Description: "保存配置"},
		{ID: 23, Path: "/admin/configs/:id", Method: "DELETE", Group: "系统配置", Description: "删除配置"},
		{ID: 24, Path: "/admin/configs/refresh", Method: "POST", Group: "系统配置", Description: "刷新配置缓存"},
		{ID: 25, Path: "/admin/configs/:id", Method: "PUT", Group: "系统配置", Description: "编辑配置"},
		// 操作日志 (26-29)
		{ID: 26, Path: "/admin/operation-logs", Method: "GET", Group: "操作日志", Description: "日志列表"},
		{ID: 27, Path: "/admin/operation-logs/:id", Method: "GET", Group: "操作日志", Description: "日志详情"},
		{ID: 28, Path: "/admin/operation-logs/:id", Method: "DELETE", Group: "操作日志", Description: "删除日志"},
		{ID: 29, Path: "/admin/operation-logs", Method: "DELETE", Group: "操作日志", Description: "清空日志"},
		// 租户管理 (30-34)：仅平台租户可见，复制给新租户的模板会整棵跳过
		{ID: 30, Path: "/admin/tenants", Method: "GET", Group: "租户管理", Description: "租户列表"},
		{ID: 31, Path: "/admin/tenants", Method: "POST", Group: "租户管理", Description: "创建租户"},
		{ID: 32, Path: "/admin/tenants/:id", Method: "GET", Group: "租户管理", Description: "租户详情"},
		{ID: 33, Path: "/admin/tenants/:id", Method: "PUT", Group: "租户管理", Description: "更新租户"},
		{ID: 34, Path: "/admin/tenants/:id", Method: "DELETE", Group: "租户管理", Description: "删除租户"},
		// 角色 API 授权与租户功能分配（35-39）。显式登记后，租户管理员/普通角色也能通过菜单获得授权。
		{ID: 35, Path: "/admin/apis/:id", Method: "GET", Group: "API管理", Description: "API详情"},
		{ID: 36, Path: "/admin/roles/:id/apis", Method: "GET", Group: "角色管理", Description: "角色已授权接口"},
		{ID: 37, Path: "/admin/roles/:id/apis", Method: "PUT", Group: "角色管理", Description: "分配角色接口"},
		{ID: 38, Path: "/admin/tenants/:id/menus", Method: "GET", Group: "租户管理", Description: "租户功能分配详情"},
		{ID: 39, Path: "/admin/tenants/:id/menus", Method: "PUT", Group: "租户管理", Description: "保存租户功能分配"},
	}
}

// defaultMenus 返回完整的内置菜单树（目录、菜单、按钮），
// 每个节点挂接它授权的 API。参数 a 是 defaultAPIs 的结果，
// 因此 a[n-1] 即 ID 为 n 的 API。
func defaultMenus(a []model.SysAPI) []model.SysMenu {
	return []model.SysMenu{
		// ── 系统管理（目录）──
		{ID: 1, ParentID: 0, Name: "系统管理", Path: "/system", Icon: "Setting", Sort: 1, Type: 0, Visible: 1, Status: 1},

		// ── 用户管理 ──
		{ID: 2, ParentID: 1, Name: "用户管理", Path: "/system/user", Component: "system/user/index", Icon: "User", Sort: 1, Type: 1, Permission: "system:user:list", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[0]}},
		{ID: 20, ParentID: 2, Name: "用户详情", Sort: 1, Type: 2, Permission: "system:user:query", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[2]}},
		{ID: 21, ParentID: 2, Name: "新增用户", Sort: 2, Type: 2, Permission: "system:user:add", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[1]}},
		{ID: 22, ParentID: 2, Name: "编辑用户", Sort: 3, Type: 2, Permission: "system:user:edit", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[2], a[3]}},
		{ID: 23, ParentID: 2, Name: "删除用户", Sort: 4, Type: 2, Permission: "system:user:delete", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[4]}},

		// ── 角色管理 ──
		{ID: 3, ParentID: 1, Name: "角色管理", Path: "/system/role", Component: "system/role/index", Icon: "UserFilled", Sort: 2, Type: 1, Permission: "system:role:list", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[5]}},
		{ID: 30, ParentID: 3, Name: "角色详情", Sort: 1, Type: 2, Permission: "system:role:query", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[7]}},
		{ID: 31, ParentID: 3, Name: "新增角色", Sort: 2, Type: 2, Permission: "system:role:add", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[6]}},
		{ID: 32, ParentID: 3, Name: "编辑角色", Sort: 3, Type: 2, Permission: "system:role:edit", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[7], a[8], a[10], a[35], a[36]}},
		{ID: 33, ParentID: 3, Name: "删除角色", Sort: 4, Type: 2, Permission: "system:role:delete", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[9]}},

		// ── 菜单管理 ──
		{ID: 4, ParentID: 1, Name: "菜单管理", Path: "/system/menu", Component: "system/menu/index", Icon: "Menu", Sort: 3, Type: 1, Permission: "system:menu:list", Visible: 1, Status: 1},
		{ID: 40, ParentID: 4, Name: "菜单详情", Sort: 1, Type: 2, Permission: "system:menu:query", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[12]}},
		{ID: 41, ParentID: 4, Name: "新增菜单", Sort: 2, Type: 2, Permission: "system:menu:add", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[11]}},
		{ID: 42, ParentID: 4, Name: "编辑菜单", Sort: 3, Type: 2, Permission: "system:menu:edit", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[12], a[13]}},
		{ID: 43, ParentID: 4, Name: "删除菜单", Sort: 4, Type: 2, Permission: "system:menu:delete", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[14]}},

		// ── 系统配置 ──
		{ID: 5, ParentID: 1, Name: "系统配置", Path: "/system/config", Component: "system/config/index", Icon: "Tools", Sort: 4, Type: 1, Permission: "system:config:list", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[19]}},
		{ID: 50, ParentID: 5, Name: "保存配置", Sort: 1, Type: 2, Permission: "system:config:edit", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[21], a[23], a[24]}},
		{ID: 51, ParentID: 5, Name: "新增配置", Sort: 2, Type: 2, Permission: "system:config:add", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[20]}},
		{ID: 52, ParentID: 5, Name: "删除配置", Sort: 3, Type: 2, Permission: "system:config:delete", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[22]}},

		// ── 操作日志 ──
		{ID: 6, ParentID: 1, Name: "操作日志", Path: "/system/operlog", Component: "system/operlog/index", Icon: "Document", Sort: 5, Type: 1, Permission: "system:operlog:list", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[25], a[26]}},
		{ID: 60, ParentID: 6, Name: "删除日志", Sort: 1, Type: 2, Permission: "system:operlog:delete", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[27]}},
		{ID: 61, ParentID: 6, Name: "清空日志", Sort: 2, Type: 2, Permission: "system:operlog:clear", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[28]}},

		// ── 租户管理（平台专属：创建新租户时该子树会被整体排除，不复制给租户）──
		{ID: 7, ParentID: 0, Name: "租户管理", Path: "/system/tenant", Component: "system/tenant/index", Icon: "OfficeBuilding", Sort: 6, Type: 1, Permission: "system:tenant:list", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[29]}},
		{ID: 70, ParentID: 7, Name: "租户详情", Sort: 1, Type: 2, Permission: "system:tenant:query", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[31]}},
		{ID: 71, ParentID: 7, Name: "新增租户", Sort: 2, Type: 2, Permission: "system:tenant:add", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[30]}},
		{ID: 72, ParentID: 7, Name: "编辑租户", Sort: 3, Type: 2, Permission: "system:tenant:edit", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[32], a[37], a[38]}},
		{ID: 73, ParentID: 7, Name: "删除租户", Sort: 4, Type: 2, Permission: "system:tenant:delete", Visible: 1, Status: 1,
			APIs: []model.SysAPI{a[33]}},
	}
}

// SeedPlatformExtras 幂等补充“平台租户专属”的内置 API 与菜单（租户管理），
// 并把它授权给平台超管角色。该函数面向“已有多租户改造前数据”的升级安装：
// 全新安装时 defaultAPIs/defaultMenus 已包含这些内容，因此函数内按存在性跳过。
func SeedPlatformExtras() error {
	apis := defaultAPIs()
	var createdMenus []model.SysMenu

	// 补充缺失的租户管理 API（按固定 ID 判断，已存在则跳过）。
	for _, api := range apis {
		if api.ID < 30 {
			continue
		}
		var n int64
		if err := DB.Model(&model.SysAPI{}).Where("id = ?", api.ID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			if err := DB.Create(&api).Error; err != nil {
				return err
			}
		}
	}

	// 补充缺失的“租户管理”菜单子树（ID 7/70-73）。
	menus := defaultMenus(apis)
	for i := range menus {
		m := menus[i]
		if m.ID != 7 && m.ParentID != 7 {
			continue
		}
		var n int64
		if err := DB.Model(&model.SysMenu{}).Where("id = ?", m.ID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		m.TenantID = model.PlatformTenantID
		if err := DB.Create(&m).Error; err != nil {
			return err
		}
		createdMenus = append(createdMenus, m)
	}
	// 已存在的内置菜单也要补齐新增的 API 关联（升级既有安装）。
	if err := syncBuiltInMenuAPIs(menus); err != nil {
		return err
	}
	if len(createdMenus) == 0 {
		return nil
	}

	// 新菜单挂到平台超管角色（Append 追加，不清动既有授权）。
	var role model.SysRole
	if err := DB.Where("tenant_id = ? AND code = ?", model.PlatformTenantID, "admin").First(&role).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			Log.Warn("seed platform extras: platform super admin role not found, skipped")
			return nil
		}
		return err
	}
	if err := DB.Model(&role).Association("Menus").Append(createdMenus); err != nil {
		return err
	}
	Log.Info("seed platform extras: tenant management menus attached to platform admin")
	return nil
}

// syncBuiltInMenuAPIs 幂等补齐平台内置菜单缺失的 API 关联。
func syncBuiltInMenuAPIs(menus []model.SysMenu) error {
	for i := range menus {
		if len(menus[i].APIs) == 0 {
			continue
		}
		var existing model.SysMenu
		err := DB.Preload("APIs").
			Where("tenant_id = ? AND id = ?", model.PlatformTenantID, menus[i].ID).
			First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		have := make(map[uint]bool, len(existing.APIs))
		for _, api := range existing.APIs {
			have[api.ID] = true
		}
		var missing []model.SysAPI
		for _, api := range menus[i].APIs {
			if !have[api.ID] {
				missing = append(missing, api)
			}
		}
		if len(missing) > 0 {
			if err := DB.Model(&existing).Association("APIs").Append(missing); err != nil {
				return err
			}
		}
	}
	return nil
}

// syncPostgresSequences 在显式主键播种后把 PostgreSQL 序列推进到当前最大值。
// MySQL 的 AUTO_INCREMENT 会自动推进，无需处理。
func syncPostgresSequences() error {
	if DB == nil || DB.Dialector.Name() != "postgres" {
		return nil
	}
	tables := []string{"sys_tenant", "sys_user", "sys_role", "sys_menu", "sys_api", "sys_config", "sys_operation_log"}
	for _, table := range tables {
		statement := fmt.Sprintf(
			"SELECT setval(pg_get_serial_sequence('%s', 'id'), GREATEST(COALESCE((SELECT MAX(id) FROM %s), 1), 1), true)",
			table, table,
		)
		if err := DB.Exec(statement).Error; err != nil {
			return fmt.Errorf("table %s: %w", table, err)
		}
	}
	return nil
}
