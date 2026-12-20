package tasks

// 任务类型名常量。
// 命名约定：任务类型名采用 “分组:动作” 的形式，例如 "email:send" 表示发送邮件任务。
const (
	TypeEmailSend = "email:send"
	TypeCleanup   = "system:cleanup"
)
