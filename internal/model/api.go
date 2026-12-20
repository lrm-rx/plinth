package model

// SysAPI 描述一个后端接口（API 权限点），对应 sys_api 表。
// 「Method（HTTP 方法）+ Path（路径）」唯一确定一个接口，Casbin 的权限策略
// 即以 (角色, 路径, 方法) 三元组形式落在这些接口上；Group/Description 除了描述
// 用途，还会被 middleware.OperationLog 用来给审计日志标注模块(module)与动作(action)。
// 接口与菜单经 sys_menu_api 中间表多对多关联（见 SysMenu.APIs）。
type SysAPI struct {
	ID          uint   `json:"id" gorm:"primaryKey"`
	Path        string `json:"path" gorm:"size:255;not null"`
	Method      string `json:"method" gorm:"size:16;not null"`
	Group       string `json:"group" gorm:"size:64"`
	Description string `json:"description" gorm:"size:255"`
	BaseModel
}

// TableName 显式固定表名，覆盖 GORM 默认的「结构体名复数化 + 下划线」命名规则
// （例如 SysAPI 默认会被映射为 sys_apis，这里手动指定为 sys_api）。
func (SysAPI) TableName() string {
	return "sys_api"
}
