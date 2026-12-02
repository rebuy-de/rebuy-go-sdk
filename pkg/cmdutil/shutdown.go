package cmdutil

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

var (
	shutdownMu    sync.Mutex
	shutdownFuncs []func(context.Context) error
)

func registerShutdown(fn func(context.Context) error) {
	shutdownMu.Lock()
	defer shutdownMu.Unlock()
	shutdownFuncs = append(shutdownFuncs, fn)
}

func runShutdown(ctx context.Context) {
	shutdownMu.Lock()
	funcs := shutdownFuncs
	shutdownFuncs = nil
	shutdownMu.Unlock()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()

	for i := len(funcs) - 1; i >= 0; i-- {
		err := funcs[i](ctx)
		if err != nil {
			slog.Warn("shutdown failed", "error", err)
		}
	}
}
