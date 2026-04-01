package logger

import (
	"os"
	"sync"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var (
	instance *zap.Logger
	once     sync.Once
)

// Get returns the singleton zap logger instance.
func Get() *zap.Logger {
	once.Do(func() {
		env := os.Getenv("APP_ENV")

		var cfg zap.Config
		if env == "production" {
			cfg = zap.NewProductionConfig()
		} else {
			cfg = zap.NewDevelopmentConfig()
			cfg.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
		}

		var err error
		instance, err = cfg.Build()
		if err != nil {
			panic("failed to initialize logger: " + err.Error())
		}
	})
	return instance
}

// Sync flushes any buffered log entries.
func Sync() {
	if instance != nil {
		_ = instance.Sync()
	}
}
