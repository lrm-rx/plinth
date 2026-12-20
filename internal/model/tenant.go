package model

// PlatformTenantID 是“平台”租户的固定 ID：平台超级管理员、租户管理
// 等平台级能力以及作为模板使用的默认菜单树都归属该租户。
// 各业务表 tenant_id 列约定：0 表示平台租户，其余为 sys_tenant 中租户的 ID。
const PlatformTenantID uint = 0

// PlatformTenantCode 是平台租户的固定编码。登录平台管理时可省略
// tenant_code，后端默认解析到平台租户（见 AuthService.Login）。
const PlatformTenantCode = "platform"

// SysTenant 是多租户模型中的“租户”，对应 sys_tenant 表。
// 租户之间的用户/角色/菜单/配置等数据完全隔离；Code 全局唯一，
// 是用户登录时用来定位自己所属租户的标识。
type SysTenant struct {
	ID     uint   `json:"id" gorm:"primaryKey"`
	Code   string `json:"code" gorm:"uniqueIndex;size:64;not null;comment:租户编码(全局唯一，登录用)"`
	Name   string `json:"name" gorm:"size:128;not null;comment:租户名称"`
	Status int8   `json:"status" gorm:"default:1;comment:1-正常 0-停用"`
	Remark string `json:"remark" gorm:"size:255"`
	BaseModel
}

// TableName 显式固定表名，覆盖 GORM 默认的「结构体名复数化 + 下划线」命名规则。
func (SysTenant) TableName() string {
	return "sys_tenant"
}
