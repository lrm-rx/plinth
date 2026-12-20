package setting

import (
	"context"

	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

// definition 描述一个内置配置项：包含默认值、类型与其它元数据。
// registry（注册表）是这些配置的唯一权威来源：既用来向数据库播种初始值，
// 也作为缓存与数据库双双未命中时的兜底默认值。
type definition struct {
	Group    string
	Key      string
	Name     string
	Type     string // 配置值类型：string | int | bool | float | text | json | select
	Value    string
	Options  string
	Remark   string
	IsPublic bool
}

// ResourceDomainKey 是“资源域名”配置项的 key；单独定义常量，方便其它包引用、避免魔法字符串。
const ResourceDomainKey = "site.resource_domain"

// registry 列出全部内置配置（注册表）。新增可调配置只需在此追加一项：
// 下次启动时会（幂等地）把缺失项写入数据库，之后可在管理后台编辑。
var registry = []definition{
	{Group: "站点", Key: "site.name", Name: "站点名称", Type: "string", Value: "Plinth Admin", IsPublic: true, Remark: "登录页 / 浏览器标题"},
	{Group: "站点", Key: "site.logo", Name: "站点 Logo", Type: "string", Value: "", IsPublic: true, Remark: "Logo 图片 URL"},
	{Group: "站点", Key: ResourceDomainKey, Name: "资源域名", Type: "string", Value: "", IsPublic: true, Remark: "静态资源域名，如 https://cdn.example.com；留空使用当前域名"},
	{Group: "站点", Key: "site.description", Name: "站点描述", Type: "text", Value: "后台管理系统", IsPublic: true},
	{Group: "站点", Key: "site.copyright", Name: "版权信息", Type: "string", Value: "", IsPublic: true},
	{Group: "站点", Key: "site.icp", Name: "ICP 备案号", Type: "string", Value: "", IsPublic: true},

	{Group: "用户", Key: "user.allow_register", Name: "允许注册", Type: "bool", Value: "false", Remark: "是否开放自助注册"},
	{Group: "用户", Key: "user.default_role", Name: "默认角色编码", Type: "string", Value: "", Remark: "注册用户默认角色"},

	{Group: "安全", Key: "security.login_fail_limit", Name: "登录失败锁定次数", Type: "int", Value: "5"},
	{Group: "安全", Key: "security.login_lock_minutes", Name: "锁定时长(分钟)", Type: "int", Value: "15"},
	{Group: "安全", Key: "security.password_min_length", Name: "密码最小长度", Type: "int", Value: "6"},

	{Group: "日志", Key: "log.operation_retain_days", Name: "操作日志保留天数", Type: "int", Value: "30", Remark: "留存清理任务读取此值，0 表示不清理"},
}

// defaultValue 返回 key 对应的编译期内置默认值；未知 key 返回空字符串。
func defaultValue(key string) string {
	for i := range registry {
		if registry[i].Key == key {
			return registry[i].Value
		}
	}
	return ""
}

// seedDefaults 把注册表中“数据库里还没有（按 key 匹配）”的配置插入数据库。
// 这样老部署升级后会自动获得新增的配置，同时又不会覆盖管理员已改过的值（幂等播种）。
func seedDefaults(ctx context.Context) error {
	for _, d := range registry {
		exists, err := repo.Exists(ctx, &repository.QueryOptions{
			Where: map[string]interface{}{"key": d.Key},
		})
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := repo.Create(ctx, &model.SysConfig{
			Group:    d.Group,
			Key:      d.Key,
			Name:     d.Name,
			Type:     d.Type,
			Value:    d.Value,
			Options:  d.Options,
			Remark:   d.Remark,
			IsPublic: d.IsPublic,
			Editable: true,
			Builtin:  true,
		}); err != nil {
			return err
		}
	}
	return nil
}
