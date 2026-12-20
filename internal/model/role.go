package model

// SuperAdminRoleCode 是系统保留的超管角色编码，拥有该角色的用户将绕过全部 RBAC
// 权限校验。该角色由种子数据（seeder）创建，编码不可复用于其他角色，角色也不得删除。
const SuperAdminRoleCode = "admin"

// SysRole 是角色模型，对应 sys_role 表。Code 在“同一租户内”唯一（组合唯一索引
// uni_role_tenant_code），登录后写入 JWT 与 gin.Context，CasbinRBAC 以
// “租户ID:角色编码”为判断主体——因此角色改名不影响已登录用户的权限；
// Menus 经 sys_role_menu 中间表与该角色可见的菜单（含其绑定的接口）多对多关联，
// 是「角色 → 权限」数据的核心纽带。TenantID 用于租户间数据隔离（0=平台租户）。
type SysRole struct {
	ID       uint      `json:"id" gorm:"primaryKey"`
	TenantID uint      `json:"tenant_id" gorm:"uniqueIndex:uni_role_tenant_code,priority:1;default:0;comment:所属租户ID(0=平台)"`
	Name     string    `json:"name" gorm:"size:64;not null"`
	Code     string    `json:"code" gorm:"size:64;not null;uniqueIndex:uni_role_tenant_code,priority:2"`
	Sort     int       `json:"sort" gorm:"default:0"`
	Status   int8      `json:"status" gorm:"default:1;comment:1-正常 0-禁用"`
	Remark   string    `json:"remark" gorm:"size:255"`
	Menus    []SysMenu `json:"menus,omitempty" gorm:"many2many:sys_role_menu;"`
	BaseModel
}

// TableName 显式固定表名，覆盖 GORM 默认的「结构体名复数化 + 下划线」命名规则。
func (SysRole) TableName() string {
	return "sys_role"
}
