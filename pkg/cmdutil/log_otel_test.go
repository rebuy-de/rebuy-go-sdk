package cmdutil

import (
	"context"
	"log/slog"
	"net"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	"google.golang.org/grpc"
)

type fakeLogsCollector struct {
	collogspb.UnimplementedLogsServiceServer

	mu   sync.Mutex
	logs []string
}

func (c *fakeLogsCollector) Export(ctx context.Context, req *collogspb.ExportLogsServiceRequest) (*collogspb.ExportLogsServiceResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, rl := range req.ResourceLogs {
		for _, sl := range rl.ScopeLogs {
			for _, record := range sl.LogRecords {
				c.logs = append(c.logs, record.Body.GetStringValue())
			}
		}
	}

	return &collogspb.ExportLogsServiceResponse{}, nil
}

type otelTestRunner struct{}

func (otelTestRunner) Bind(*cobra.Command) error { return nil }

func (otelTestRunner) Run(ctx context.Context, _ []string) error {
	slog.InfoContext(ctx, "test-log")
	slog.DebugContext(ctx, "filtered-log")
	return nil
}

func TestWithLogToGraylogOtel(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	collector := new(fakeLogsCollector)
	server := grpc.NewServer()
	collogspb.RegisterLogsServiceServer(server, collector)
	go server.Serve(listener)
	defer server.Stop()

	cmd := New("otel-test", "",
		WithLogToGraylog(),
		WithRunner(otelTestRunner{}),
	)
	cmd.SetArgs([]string{"--otel-endpoint", listener.Addr().String()})

	err = cmd.Execute()
	require.NoError(t, err)

	collector.mu.Lock()
	defer collector.mu.Unlock()

	require.Equal(t, []string{"test-log"}, collector.logs)
}
