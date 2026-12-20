package app

import (
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

var Log *zap.SugaredLogger

func InitLogger() {
	cfg := Cfg.Log

	level := zapcore.InfoLevel
	switch cfg.Level {
	case "debug":
		level = zapcore.DebugLevel
	case "warn":
		level = zapcore.WarnLevel
	case "error":
		level = zapcore.ErrorLevel
	}

	// 定制字段编码：时间字段键名改为 time、使用 ISO8601 时间格式、日志级别大写显示。
	encoderConfig := zap.NewProductionEncoderConfig()
	encoderConfig.TimeKey = "time"
	encoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	encoderConfig.EncodeLevel = zapcore.CapitalLevelEncoder

	var encoder zapcore.Encoder
	if cfg.Format == "json" {
		encoder = zapcore.NewJSONEncoder(encoderConfig)
	} else {
		encoder = zapcore.NewConsoleEncoder(encoderConfig)
	}

	// lumberjack 负责按大小轮转日志文件：单个文件写满 MaxSize（MB）即切分归档。
	fileWriter := &lumberjack.Logger{
		Filename:   cfg.Directory + "/app.log",
		MaxSize:    cfg.MaxSize,
		MaxBackups: cfg.MaxBackups,
		MaxAge:     cfg.MaxAge,
		Compress:   true, // 轮转的旧日志 gzip 压缩，省磁盘
		LocalTime:  true, // 轮转文件名用本地时间，与业务时区一致
	}

	// 双路输出：同一条日志同时写向标准输出与日志文件，共用同一编码器和日志级别。
	core := zapcore.NewTee(
		zapcore.NewCore(encoder, zapcore.AddSync(os.Stdout), level),
		zapcore.NewCore(encoder, zapcore.AddSync(fileWriter), level),
	)

	// AddCaller 让日志携带调用方文件与行号；Skip(1) 跳过 Sugar 封装层，
	// 使记录到的位置指向真正的业务代码。
	logger := zap.New(core, zap.AddCaller(), zap.AddCallerSkip(1))
	Log = logger.Sugar()
}
