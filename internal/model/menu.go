package model

// SysMenu 是「目录/菜单/按钮」权限树节点模型，对应 sys_menu 表。
// 节点通过 ParentID 自关联组成三级树：目录与菜单用于前端侧边栏渲染与路由生成，
// 按钮用于控制页面内的操作入口；三者由 Type 区分，Visible/Status 分别控制显隐与启停
// （见各字段的 gorm comment）。
// 关联结构：角色经 sys_role_menu 中间表与菜单多对多关联（SysRole.Menus），
// 菜单又经 sys_menu_api 中间表与接口多对多关联（下方 APIs），
// 由此把「角色 → 菜单 → 接口」串成权限数据，供 CasbinRBAC 中间件消费。
type SysMenu struct {
	ID       uint `json:"id" gorm:"primaryKey"`
	TenantID uint `json:"tenant_id" gorm:"index;default:0;comment:所属租户ID(0=平台模板)"`
	// TemplateID 记录该菜单在“平台模板菜单”中的来源 ID（租户副本才有值，平台模板为 0）。
	// 平台按模板 ID 给租户分配菜单/模块白名单时，用它把“平台模板集”映射到各租户的副本。
	// 值为 0 且 tenant_id>0 的菜单视为租户自定义菜单。
	TemplateID uint   `json:"-" gorm:"index;default:0;comment:来源平台模板菜单ID(0=非模板)"`
	ParentID   uint   `json:"parent_id" gorm:"default:0;comment:父菜单ID"`
	Name       string `json:"name" gorm:"size:64;not null"`
	Path       string `json:"path" gorm:"size:255"`
	Component  string `json:"component" gorm:"size:255"`
	Icon       string `json:"icon" gorm:"size:64"`
	Sort       int    `json:"sort" gorm:"default:0"`
	Type       int8   `json:"type" gorm:"comment:0-目录 1-菜单 2-按钮"`
	Permission string `json:"permission" gorm:"size:128;comment:权限标识"`
	Visible    int8   `json:"visible" gorm:"default:1;comment:1-显示 0-隐藏"`
	Status     int8   `json:"status" gorm:"default:1;comment:1-正常 0-禁用"`
	// APIs 是当前菜单绑定的接口列表，经 sys_menu_api 中间表与 SysAPI 多对多关联。
	// 接口字典(sys_api)为平台全局共享：同一接口 ID 可被不同租户的菜单复用。
	APIs []SysAPI `json:"apis,omitempty" gorm:"many2many:sys_menu_api;"`
	// Children 是子节点列表，用于向前端返回整棵树；gorm:"-" 表示它不是数据库字段，
	// 仅由服务端按 ParentID 递归组装；omitempty 让空树在 JSON 中省略该键。
	Children []*SysMenu `json:"children,omitempty" gorm:"-"`
	BaseModel
}

// TableName 显式固定表名，覆盖 GORM 默认的「结构体名复数化 + 下划线」命名规则。
func (SysMenu) TableName() string {
	return "sys_menu"
}
