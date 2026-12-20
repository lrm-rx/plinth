package app

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/fx"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DB 是全局 GORM 数据库句柄；模型迁移、业务查询与 Casbin 适配器都依赖它。
// fx 的 NewDatabase 在创建连接时会回填该句柄。
var DB *gorm.DB

// NewDatabase 创建并配置 GORM 数据库连接（连接池参数见下方说明），
// 同时把结果写入全局 DB，供仓储层等按旧方式读取。
// 连接创建成功后注册 fx 生命周期钩子：应用关闭时关闭底层连接池。
func NewDatabase(lc fx.Lifecycle) (*gorm.DB, error) {
	cfg := Cfg.Database

	// 把配置中的字符串日志级别映射成 GORM 的日志级别；未配置时默认 Info（记录全部 SQL）。
	gormLogLevel := logger.Info
	switch cfg.LogLevel {
	case "silent":
		gormLogLevel = logger.Silent
	case "error":
		gormLogLevel = logger.Error
	case "warn":
		gormLogLevel = logger.Warn
	}

	gormConfig := &gorm.Config{
		Logger: newGormLogger(gormLogLevel),
		// 把驱动层错误翻译成 gorm 哨兵错误，便于 errors.Is(err, gorm.ErrDuplicatedKey) 等判断
		TranslateError: true,
	}

	// 按 driver 选择 GORM 驱动并传入对应格式的 DSN（拼接规则见 DatabaseConfig.DSN），
	// 目前只支持 postgres 与 mysql。
	var dialector gorm.Dialector
	switch cfg.Driver {
	case "postgres":
		dialector = postgres.Open(cfg.DSN(Cfg.Timezone))
	case "mysql":
		dialector = mysql.Open(cfg.DSN(Cfg.Timezone))
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", cfg.Driver)
	}

	db, err := gorm.Open(dialector, gormConfig)
	if err != nil {
		return nil, fmt.Errorf("connect database failed: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB failed: %w", err)
	}

	// 连接池调优：限制空闲/最大连接数，并让每条连接最长复用 1 小时，
	// 防止数据库服务端（如 MySQL 的 wait_timeout）断开后继续复用失效连接。
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetConnMaxLifetime(time.Hour)

	DB = db

	// 应用关闭时关闭底层连接池，释放数据库连接。
	lc.Append(fx.Hook{
		OnStop: func(ctx context.Context) error {
			return sqlDB.Close()
		},
	})

	return db, nil
}
