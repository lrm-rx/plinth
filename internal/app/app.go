// Package app 是应用的基础设施装配层：负责加载配置并对外提供
// “日志、数据库、Redis、Casbin、缓存、本地存储、异步任务管理器”
// 等组件的 fx 构造器与生命周期管理（见 Core）。
//
// 各组件在启动早期仍以包级句柄（DB/Redis/Log 等）暴露，供仓储层等
// 遗留代码直接读取；fx 构造器在创建组件的同时会回填这些句柄，
// 保证两种使用方式读到的是同一个实例。
package app

import (
	"fmt"
)

// Load 在构建 fx 容器之前执行应用的前置装配：
// 读取配置文件 → 设置进程时区 → 初始化日志。
// 之所以放在 fx 之外：这些步骤是后续所有 fx 构造器读取 app.Cfg / app.Log 的前提。
func Load(cfgFile string) error {
	if err := InitConfig(cfgFile); err != nil {
		return fmt.Errorf("init config: %w", err)
	}
	replacedDefaultSecret := isInsecureJWTSecret(Cfg.JWT.Secret)
	if err := replaceInsecureJWTSecret(); err != nil {
		return err
	}

	if err := InitTimezone(); err != nil {
		return fmt.Errorf("init timezone: %w", err)
	}

	InitLogger()
	Log.Info("config loaded successfully")
	Log.Infof("timezone set to %s", Cfg.Timezone)

	if replacedDefaultSecret {
		Log.Warn("jwt.secret 仍为示例默认值，已为本进程生成随机临时密钥；请在配置中设置固定强密钥")
	}

	return nil
}
