package model

// SysConfig 表示一条「运行期可动态维护、可在管理后台编辑」的系统配置项，
// 与 config.yaml 区分开：config.yaml 保存的是引导/基础设施配置
// （数据库、Redis、JWT 密钥等），改动需重启生效；而本表配置存于数据库，
// 支持在线修改即时生效。所有 Value 统一以字符串存储；Type 字段
// （string/int/bool/float/json/text/select）告诉前端 UI 渲染何种输入控件，
// 代码侧的类型化读取方法也据此把字符串解析成对应类型。
type SysConfig struct {
	ID       uint   `json:"id" gorm:"primaryKey"`
	TenantID uint   `json:"tenant_id" gorm:"uniqueIndex:uni_config_tenant_key,priority:1;default:0;comment:所属租户ID(0=平台)"`
	Group    string `json:"group" gorm:"size:64;index;comment:分组"`
	Key      string `json:"key" gorm:"size:128;not null;uniqueIndex:uni_config_tenant_key,priority:2;comment:配置键"`
	Name     string `json:"name" gorm:"size:128;comment:显示名"`
	Value    string `json:"value" gorm:"type:text;comment:值(统一字符串存储)"`
	Type     string `json:"type" gorm:"size:16;default:string;comment:string/int/bool/float/json/text/select"`
	Options  string `json:"options" gorm:"type:text;comment:select 选项或校验规则(JSON)"`
	IsPublic bool   `json:"is_public" gorm:"default:false;comment:是否免鉴权可读"`
	Editable bool   `json:"editable" gorm:"default:true;comment:是否允许后台编辑"`
	Builtin  bool   `json:"builtin" gorm:"default:false;comment:内置(不可删除)"`
	Sort     int    `json:"sort" gorm:"default:0"`
	Remark   string `json:"remark" gorm:"size:255"`
	BaseModel
}

// TableName 显式固定表名，覆盖 GORM 默认的「结构体名复数化 + 下划线」命名规则。
func (SysConfig) TableName() string {
	return "sys_config"
}
