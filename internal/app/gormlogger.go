package app

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// zapGormLogger 把 GORM 的日志器适配到应用的 zap 日志器上，使 SQL 日志
// 结构化输出、与应用其他日志写入同一批文件/标准输出，并受统一日志级别控制；
// 而不是走标准库 log 的 ANSI 彩色输出（写入文件后会变成乱码）。
type zapGormLogger struct {
	level         gormlogger.LogLevel
	slowThreshold time.Duration
}

func newGormLogger(level gormlogger.LogLevel) gormlogger.Interface {
	return &zapGormLogger{level: level, slowThreshold: 200 * time.Millisecond}
}

// LogMode 返回一个设置了新日志级别的新日志器（复制自身，不改动原对象）。
func (l *zapGormLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	nl := *l
	nl.level = level
	return &nl
}

func (l *zapGormLogger) Info(_ context.Context, msg string, args ...interface{}) {
	if l.level >= gormlogger.Info {
		Log.Infof(msg, args...)
	}
}

func (l *zapGormLogger) Warn(_ context.Context, msg string, args ...interface{}) {
	if l.level >= gormlogger.Warn {
		Log.Warnf(msg, args...)
	}
}

func (l *zapGormLogger) Error(_ context.Context, msg string, args ...interface{}) {
	if l.level >= gormlogger.Error {
		Log.Errorf(msg, args...)
	}
}

// Trace 会在每条 SQL 执行后由 GORM 回调，按“出错 / 慢查询 / 正常”三档分别记录。
func (l *zapGormLogger) Trace(_ context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.level <= gormlogger.Silent {
		return
	}
	elapsed := time.Since(begin)
	sql, rows := fc()
	// 查不到记录（ErrRecordNotFound）属于正常业务分支，不按 SQL 错误记录。
	switch {
	case err != nil && l.level >= gormlogger.Error && !errors.Is(err, gorm.ErrRecordNotFound):
		Log.Errorw("gorm sql error", "elapsed", elapsed.String(), "rows", rows, "sql", sql, "err", err)
	case l.slowThreshold > 0 && elapsed > l.slowThreshold && l.level >= gormlogger.Warn:
		Log.Warnw("gorm slow sql", "elapsed", elapsed.String(), "rows", rows, "sql", sql)
	case l.level >= gormlogger.Info:
		Log.Infow("gorm sql", "elapsed", elapsed.String(), "rows", rows, "sql", sql)
	}
}
