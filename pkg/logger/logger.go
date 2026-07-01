// Package logger wraps uber-go/zap to provide a single, structured logger for
// the whole application. Using zap (instead of the standard library log) gives
// us levelled, structured, JSON-capable logging with very low allocation cost,
// which matters on hot request paths.
package logger

import (
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var global *zap.Logger

// Init builds the global logger. In production it emits JSON at the configured
// level; in development it uses a human-friendly console encoder. It is safe to
// call L() before Init — a no-op logger is returned until then.
func Init(env, level string) error {
	lvl := zap.NewAtomicLevel()
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		lvl.SetLevel(zapcore.InfoLevel)
	}

	var cfg zap.Config
	if env == "production" {
		cfg = zap.NewProductionConfig()
	} else {
		cfg = zap.NewDevelopmentConfig()
		cfg.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}
	cfg.Level = lvl
	cfg.EncoderConfig.TimeKey = "ts"
	cfg.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder

	l, err := cfg.Build(zap.AddCallerSkip(0))
	if err != nil {
		return err
	}
	global = l
	return nil
}

// L returns the global logger, or a no-op logger if Init has not run yet.
func L() *zap.Logger {
	if global == nil {
		return zap.NewNop()
	}
	return global
}

// Sync flushes any buffered log entries. Call it on shutdown.
func Sync() {
	if global != nil {
		_ = global.Sync()
	}
}
