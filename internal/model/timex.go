package model

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"
)

// jsonTimeLayout 是统一对外输出的时间格式：YYYY-MM-DD HH:mm:ss。
const jsonTimeLayout = "2006-01-02 15:04:05"

// JSONTime 用于需要对外展示的时间字段：数据库仍以原生 datetime 存储
// （通过 Value/Scan 桥接 GORM），JSON 序列化则统一输出为
// "YYYY-MM-DD HH:mm:ss"（按进程时区 time.Local，与配置的时区一致），
// 前端无需再做任何时间格式化。
type JSONTime time.Time

// MarshalJSON 输出 "YYYY-MM-DD HH:mm:ss"；零值输出空字符串。
func (t JSONTime) MarshalJSON() ([]byte, error) {
	ts := time.Time(t)
	if ts.IsZero() {
		return []byte(`""`), nil
	}
	return []byte(fmt.Sprintf("%q", ts.In(time.Local).Format(jsonTimeLayout))), nil
}

// UnmarshalJSON 同时兼容 "YYYY-MM-DD HH:mm:ss" 与标准 RFC3339 两种入参，
// 前者按进程本地时区解析、后者自带时区偏移。
func (t *JSONTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*t = JSONTime(time.Time{})
		return nil
	}
	if v, err := time.ParseInLocation(jsonTimeLayout, s, time.Local); err == nil {
		*t = JSONTime(v)
		return nil
	}
	if v, err := time.Parse(time.RFC3339, s); err == nil {
		*t = JSONTime(v)
		return nil
	}
	return fmt.Errorf("无法解析时间 %q", s)
}

// Value 实现 driver.Valuer：让 GORM 把它按 time.Time 写入数据库。
func (t JSONTime) Value() (driver.Value, error) {
	return time.Time(t), nil
}

// Scan 实现 sql.Scanner：兼容数据库返回的 time.Time 与字符串两种形态。
func (t *JSONTime) Scan(v interface{}) error {
	switch val := v.(type) {
	case nil:
		*t = JSONTime(time.Time{})
		return nil
	case time.Time:
		*t = JSONTime(val)
		return nil
	case []byte:
		return t.parseString(string(val))
	case string:
		return t.parseString(val)
	default:
		return fmt.Errorf("无法扫描类型 %T 到 JSONTime", v)
	}
}

func (t *JSONTime) parseString(s string) error {
	if s == "" {
		*t = JSONTime(time.Time{})
		return nil
	}
	if v, err := time.ParseInLocation(jsonTimeLayout, s, time.Local); err == nil {
		*t = JSONTime(v)
		return nil
	}
	if v, err := time.Parse(time.RFC3339, s); err == nil {
		*t = JSONTime(v)
		return nil
	}
	return fmt.Errorf("无法解析时间 %q", s)
}

// Time 返回对应的 time.Time，供需要原生时间的代码使用。
func (t JSONTime) Time() time.Time {
	return time.Time(t)
}
