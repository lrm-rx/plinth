package tasks

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/lrm-rx/plinth/internal/app"
)

// EmailPayload 是邮件发送任务（email:send）的载荷结构体；
// 入队方需按此 JSON 结构序列化任务参数，处理方再反序列化还原。
type EmailPayload struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

func HandleEmailSend(ctx context.Context, payload []byte) error {
	// 任务载荷是入队方按 EmailPayload 结构序列化出的 JSON，这里解析还原。
	var p EmailPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("unmarshal email payload: %w", err)
	}

	// TODO: 接入真实的邮件发送逻辑（当前仅打印日志作为占位实现）
	app.Log.Infof("[task] sending email to=%s subject=%s", p.To, p.Subject)
	return nil
}
