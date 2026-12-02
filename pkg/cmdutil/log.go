package cmdutil

import (
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/Graylog2/go-gelf/gelf"
	"github.com/lmittmann/tint"
	sloggraylog "github.com/samber/slog-graylog/v2"
	slogmulti "github.com/samber/slog-multi"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// logLevel is the shared slog.LevelVar used to dynamically control the log level.
var logLevel = new(slog.LevelVar)

// logAddSource controls whether source location is included in log output.
var logAddSource bool

// newCLIHandler creates the appropriate CLI handler based on configuration.
// Otherwise, on a TTY it uses tint for colorized output; on a non-TTY it uses
// tint without color and with a longer timestamp.
func newCLIHandler() slog.Handler {
	if term.IsTerminal(int(os.Stderr.Fd())) {
		return tint.NewHandler(os.Stderr, &tint.Options{
			Level:      logLevel,
			TimeFormat: time.TimeOnly,
			AddSource:  logAddSource,
		})
	}

	return tint.NewHandler(os.Stderr, &tint.Options{
		Level:      logLevel,
		TimeFormat: time.DateTime,
		NoColor:    true,
		AddSource:  logAddSource,
	})
}

// reconfigureLogger rebuilds the default logger with the current settings.
// This must be called after any change to logLevel or logAddSource.
func reconfigureLogger() {
	slog.SetDefault(slog.New(newCLIHandler()))
}

func init() {
	logLevel.Set(slog.LevelInfo)
	reconfigureLogger()
}

// WithLogVerboseFlag adds a -v/--verbose flag that sets the log level to debug
// and enables source location in log output.
func WithLogVerboseFlag() Option {
	var enabled bool

	return func(cmd *cobra.Command) error {
		cmd.PersistentFlags().BoolVarP(
			&enabled, "verbose", "v", false,
			"prints debug log messages")

		cmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
			if enabled {
				logLevel.Set(slog.LevelDebug)
				logAddSource = true
			} else {
				logLevel.Set(slog.LevelInfo)
				logAddSource = false
			}
			reconfigureLogger()
		}

		return nil
	}
}

func WithLogToGraylog() Option {
	return WithLogToGraylogHostname("")
}

// WithLogToGraylogHostname adds the flags --gelf-address and --otel-endpoint.
// Only one of them may be set. With --gelf-address, logs go to Graylog. With
// --otel-endpoint, logs go to the OTLP gRPC endpoint of an OpenTelemetry
// collector.
func WithLogToGraylogHostname(hostname string) Option {
	var (
		gelfAddress  string
		otelEndpoint string
	)

	return func(cmd *cobra.Command) error {
		cmd.PersistentFlags().StringVar(
			&gelfAddress, "gelf-address", "",
			`Address to Graylog for logging (format: "ip:port").`)
		cmd.PersistentFlags().StringVar(
			&otelEndpoint, "otel-endpoint", "",
			`OTLP gRPC endpoint of an OpenTelemetry collector for logging (format: "host:port"). Replaces Graylog.`)

		cmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
			if gelfAddress != "" && otelEndpoint != "" {
				must(fmt.Errorf("--gelf-address and --otel-endpoint are mutually exclusive"))
			}

			if otelEndpoint != "" {
				setupOtelLogging(cmd.Context(), otelEndpoint)
				return
			}

			if gelfAddress == "" {
				return
			}

			gelfWriter, err := gelf.NewWriter(gelfAddress)
			if err != nil {
				slog.Error("failed to create GELF writer", "error", err, "address", gelfAddress)
				return
			}

			graylogHandler := sloggraylog.Option{
				Level:  logLevel,
				Writer: gelfWriter,
			}.NewGraylogHandler()

			handler := slogmulti.Fanout(
				newCLIHandler(),
				graylogHandler,
			)

			logger := slog.New(handler).With(
				"facility", Name,
				"version", Version,
				"commit-sha", CommitHash,
			)

			slog.SetDefault(logger)
		}

		return nil
	}
}
