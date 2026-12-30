package cmd

import (
	"context"
	"errors"

	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/app/handlers"
	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/app/mcptools"
	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/app/templates"
	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/app/workers"
	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/dal/sqlc"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/digutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/mcputil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/pgutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/runutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"
)

func RunServer(ctx context.Context, c *dig.Container) error {
	// Register core dependencies
	err := errors.Join(
		// Provide the context to the container
		c.Provide(func() context.Context { return ctx }),

		c.Provide(templates.New),

		// Configure Database
		digutil.ProvideValue[pgutil.Schema](c, "full_example"),
		digutil.ProvideValue[pgutil.MigrationFS](c, pgutil.MigrationFS(sqlc.MigrationsFS)),
		c.Provide(pgutil.NewPool, dig.As(new(sqlc.DBTX))),
		c.Provide(sqlc.New),
		c.Invoke(pgutil.Migrate),

		// Register HTTP handlers
		webutil.ProvideHandler(c, handlers.NewIndexHandler),
		webutil.ProvideHandler(c, handlers.NewHealthHandler),
		webutil.ProvideHandler(c, handlers.NewUsersHandler),
		webutil.ProvideHandler(c, mcputil.NewHandler),

		// Register MCP tools
		digutil.ProvideValue(c, mcputil.Info{Name: "full-example", Title: "Full Example"}),
		mcputil.Provide(c, mcptools.NewListUsers),

		c.Provide(func(
			authMiddleware webutil.AuthMiddleware,
		) webutil.Middlewares {
			return webutil.Middlewares(append(
				webutil.DefaultMiddlewares(),
				authMiddleware,
			))
		}),

		// Register background workers
		runutil.ProvideWorker(c, func(redisClient *redis.Client) *workers.DataSyncWorker {
			return workers.NewDataSyncWorker(redisClient)
		}),
		runutil.ProvideWorker(c, workers.NewPeriodicTaskWorker),

		// Register the HTTP server itself
		runutil.ProvideWorker(c, webutil.NewServer),
	)
	if err != nil {
		return err
	}

	// Start all registered workers
	return runutil.RunProvidedWorkers(ctx, c)
}
