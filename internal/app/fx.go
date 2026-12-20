package app

import (
	"github.com/casbin/casbin/v2"
	"github.com/lrm-rx/plinth/internal/pkg/storage"
	"github.com/lrm-rx/plinth/internal/pkg/task"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"
	"gorm.io/gorm"
)

// Core 是三个进程（server / worker / scheduler）共用的基础设施 fx 模块：
// 把日志、数据库、Redis、Casbin、缓存存储、上传器、任务管理器统一交给
// fx 装配。各构造器之间的依赖（如 Enforcer 依赖 DB）由 fx 自动解析；
// ensureInfra 负责点名实例化全部组件，等价于改造前 app.Init 的装配步骤。
//
// 使用示例（见 cmd/server/main.go）：
//
//	fx.New(app.Core(), repository.Module(), server.EngineModule(),
//	      admin.Module(), api.Module(), …).Run()
func Core() fx.Option {
	return fx.Module("core",
		fx.Provide(NewDatabase),
		fx.Provide(NewRedis),
		fx.Provide(NewEnforcer),
		fx.Provide(NewUploader),
		fx.Provide(NewTaskManager),
		fx.Invoke(ensureInfra),
	)
}

// ensureInfra 通过“声明参数”让 fx 认为全部基础设施都被需要：
// fx 是惰性装配的，只有被依赖的构造器才会执行；这里把五个组件
// 全部点名，保证启动时完成整套装配（与旧的 app.Init 行为一致）。
// 各句柄在对应构造器内已回填到 app.DB / app.Redis 等全局变量。
func ensureInfra(
	_ *gorm.DB,
	_ *redis.Client,
	_ *casbin.Enforcer,
	_ *storage.Local,
	_ *task.Manager,
) {
}
