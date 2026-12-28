// Package startup records startup milestones without using the database being opened.
package startup

import (
	"log/slog"
	"time"
)

// Begin logs before entering a module so even a blocked call leaves a trace.
func Begin(module string) func(error) {
	slog.Info("启动开始", "module", module)
	start := time.Now()
	return func(err error) {
		ms := float64(time.Since(start).Microseconds()) / 1000
		if err != nil {
			slog.Warn("启动异常", "module", module, "elapsed_ms", ms, "err", err)
			return
		}
		slog.Info("启动完成", "module", module, "elapsed_ms", ms)
	}
}

func Measure(module string, run func() error) error {
	done := Begin(module)
	err := run()
	done(err)
	return err
}
