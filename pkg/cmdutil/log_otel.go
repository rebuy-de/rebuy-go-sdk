package cmdutil

import (
	"context"
	"fmt"
	"log/slog"

	slogmulti "github.com/samber/slog-multi"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

func setupOtelLogging(ctx context.Context, endpoint string) {
	if ctx == nil {
		ctx = context.Background()
	}

	provider, err := newOtelLoggerProvider(ctx, endpoint)
	must(err)

	registerShutdown(provider.Shutdown)

	handler := slogmulti.Fanout(
		newCLIHandler(),
		newOtelHandler(provider),
	)

	slog.SetDefault(slog.New(handler))
}

func newOtelLoggerProvider(ctx context.Context, endpoint string) (*sdklog.LoggerProvider, error) {
	// WithFromEnv is last, so that OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES
	// override the defaults.
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(Name),
			semconv.ServiceVersion(Version),
			semconv.VCSRefHeadRevision(CommitHash),
			attribute.String("deployment.environment.name", "production"),
		),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, fmt.Errorf("create otel resource: %w", err)
	}

	exporter, err := otlploggrpc.New(ctx,
		otlploggrpc.WithEndpoint(endpoint),
		otlploggrpc.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("create otel log exporter: %w", err)
	}

	return sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter)),
	), nil
}

func newOtelHandler(provider *sdklog.LoggerProvider) slog.Handler {
	return &levelHandler{
		Handler: otelslog.NewHandler(Name,
			otelslog.WithLoggerProvider(provider),
			otelslog.WithSource(logAddSource),
		),
		level: logLevel,
	}
}

// levelHandler is necessary, because otelslog does not filter by level.
type levelHandler struct {
	slog.Handler
	level slog.Leveler
}

func (h *levelHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if level < h.level.Level() {
		return false
	}

	return h.Handler.Enabled(ctx, level)
}

func (h *levelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &levelHandler{Handler: h.Handler.WithAttrs(attrs), level: h.level}
}

func (h *levelHandler) WithGroup(name string) slog.Handler {
	return &levelHandler{Handler: h.Handler.WithGroup(name), level: h.level}
}
