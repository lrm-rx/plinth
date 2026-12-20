package app

import (
	"fmt"

	"github.com/casbin/casbin/v2"
	gormadapter "github.com/casbin/gorm-adapter/v3"
	"gorm.io/gorm"
)

// Enforcer 是全局 Casbin 权限执行器，鉴权判断都通过它完成。
var Enforcer *casbin.Enforcer

// NewEnforcer 初始化 Casbin 权限控制并回填全局 Enforcer。
// 模型文件（Cfg.Casbin.ModelPath）描述“如何判定权限”，而策略数据存在
// 数据库里（gorm-adapter 会建 casbin_rule 表），所以本构造器依赖 *gorm.DB，
// fx 会自动保证它在数据库初始化之后执行。
func NewEnforcer(db *gorm.DB) (*casbin.Enforcer, error) {
	adapter, err := gormadapter.NewAdapterByDB(db)
	if err != nil {
		return nil, fmt.Errorf("create casbin adapter failed: %w", err)
	}

	enforcer, err := casbin.NewEnforcer(Cfg.Casbin.ModelPath, adapter)
	if err != nil {
		return nil, fmt.Errorf("create casbin enforcer failed: %w", err)
	}

	// 把数据库中的策略全部加载进内存；运行时鉴权基于这份内存副本，速度更快。
	if err := enforcer.LoadPolicy(); err != nil {
		return nil, fmt.Errorf("load casbin policy failed: %w", err)
	}

	Enforcer = enforcer
	return enforcer, nil
}
