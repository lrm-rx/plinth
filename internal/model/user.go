package model

import "time"

// SysUser 是后台管理用户模型，对应 sys_user 表。字段含义与设计要点：
//   - Password：密码，数据库只存 bcrypt 加盐哈希（见 pkg/utils/hash），永不存明文；
//     json:"-" 保证它永远不会出现在任何 API 响应里，写入时即使前端误传也只进不出；
//   - TokenVersion：会话版本号。改密/禁用/删除等操作会使其自增，旧 token 携带的
//     版本号随之失配，配合 middleware.AdminAuth 的版本比对实现「旧会话立即失效」，
//     同样以 json:"-" 隐藏，不对前端暴露；
//   - Roles：用户拥有的角色，经 sys_user_role 中间表多对多关联，一个用户可拥有
//     多个角色，登录后其角色编码会写入 JWT 与 gin.Context（见 middleware）。
//   - TenantID：所属租户（0=平台租户）。用户名仅在“同一租户内”唯一（组合唯一
//     索引 uni_user_tenant_username），不同租户允许存在同名账号。
type SysUser struct {
	ID           uint   `json:"id" gorm:"primaryKey"`
	TenantID     uint   `json:"tenant_id" gorm:"uniqueIndex:uni_user_tenant_username,priority:1;default:0;comment:所属租户ID(0=平台)"`
	Username     string `json:"username" gorm:"index:idx_user_username;size:64;not null;uniqueIndex:uni_user_tenant_username,priority:2"`
	Password     string `json:"-" gorm:"size:128;not null"`
	Nickname     string `json:"nickname" gorm:"size:64"`
	Avatar       string `json:"avatar" gorm:"size:255"`
	Email        string `json:"email" gorm:"size:128"`
	Phone        string `json:"phone" gorm:"size:20"`
	Status       int8   `json:"status" gorm:"default:1;comment:1-正常 0-禁用"`
	TokenVersion int    `json:"-" gorm:"default:0;comment:会话版本，自增使旧 token 失效"`
	// LoginFailCount 是连续登录失败次数；登录成功或锁定期内用正确密码登录后清零。
	// 它是按账号维度的失败计数：比 cache 里「租户+用户名+IP」的计数更难绕过
	// （攻击者换 IP 也不会清零），用于挡住分布式撞库。
	LoginFailCount int `json:"-" gorm:"default:0;comment:连续登录失败次数"`
	// LockedUntil 非空且晚于当前时间表示账户处于锁定期。锁定期内仍校验密码：
	// 密码正确直接放行并解锁（避免攻击者用错误密码把合法用户长期锁在外面），
	// 密码错误则维持锁定、不延长锁定时长。
	LockedUntil *time.Time `json:"-" gorm:"comment:账户锁定截止时间"`
	Roles       []SysRole  `json:"roles" gorm:"many2many:sys_user_role;"`
	BaseModel
}

// TableName 显式固定表名，覆盖 GORM 默认的「结构体名复数化 + 下划线」命名规则。
func (SysUser) TableName() string {
	return "sys_user"
}
