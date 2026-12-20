package utils

import (
	"fmt"
)

// 本文件提供生成 cron 表达式字符串的辅助函数，供 task.Scheduler 注册定时任务时使用。
// 标准 cron 表达式为 5 段（分 时 日 月 周），例如 DailyAt 生成的 "0 2 * * *"；
// "@every 5m"、"@daily" 等为 asynq 支持的快捷写法。

func EverySeconds(seconds int) string {
	return fmt.Sprintf("@every %ds", seconds)
}

func EveryMinutes(minutes int) string {
	return fmt.Sprintf("@every %dm", minutes)
}

func EveryHourly() string {
	return "@hourly"
}

func EveryDaily() string {
	return "@daily"
}

// DailyAt 生成“每天 hour:minute 触发”的表达式。参数顺序为小时在前、分钟在后，
// 而 cron 表达式按“分 时”排列，故内部做了位置转换。
func DailyAt(hour, minute int) string {
	return fmt.Sprintf("%d %d * * *", minute, hour)
}

// WeeklyAt 生成“每周 weekday（0 表示周日）的 hour:minute 触发”的表达式，
// 参数顺序为 星期、时、分。
func WeeklyAt(weekday, hour, minute int) string {
	return fmt.Sprintf("%d %d * * %d", minute, hour, weekday)
}

func EveryWeek() string {
	return "@weekly"
}

// MonthlyAt 生成“每月 day 日的 hour:minute 触发”的表达式，参数顺序为 日、时、分。
func MonthlyAt(day, hour, minute int) string {
	return fmt.Sprintf("%d %d %d * *", minute, hour, day)
}

func EveryMonth() string {
	return "@monthly"
}

func EveryYearly() string {
	return "@yearly"
}
