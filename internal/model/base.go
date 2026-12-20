// Package model 定义系统的数据模型（GORM 实体），与数据库各业务表一一对应；
// 通用字段（创建/更新时间、软删除）见 BaseModel。
package model

import (
	"gorm.io/gorm"
)

// BaseModel 是被各业务模型内嵌复用的「时间戳 + 软删除」公共基类：
//   - CreatedAt / UpdatedAt：由 GORM 在插入、更新记录时自动填充，业务代码无需手动赋值；
//   - DeletedAt：软删除标记。删除记录只是写入删除时间而不是真正删行；GORM 的普通
//     查询会自动过滤已删除的行，只有显式使用 Unscoped() 才能硬删除或读出已删数据；
//     json:"-" 表示该字段不参与 JSON 序列化，避免把内部删除状态暴露给前端。
//
// 内嵌写法（如 type SysUser struct { BaseModel }）让每个业务表自动获得
// created_at / updated_at / deleted_at 三列，无需在每个结构体里重复声明。
type BaseModel struct {
	CreatedAt JSONTime       `json:"created_at" gorm:"index"`
	UpdatedAt JSONTime       `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}
