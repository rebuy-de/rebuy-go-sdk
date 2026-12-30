---
description: Reads the documentation for rebuy-go-sdk into the LLM context.
---

# General Advice

- The examples below might have a wrong import path that needs to be adjusted to the project go module.
- Always use `./buildutil` for compiling the project.
- Strings that are passed into dependency injections should have a dedicated type (`type FooParam string`) that gets
  converted back into a plain `string` in the `New*` functions.

# File main.go

The file `./main.go` should look exactly like in the example project:

```
package main

import (
	"log/slog"
	"os"

	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/cmd"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/cmdutil"
)

func main() {
	defer cmdutil.HandleExit()
	if err := cmd.NewRootCommand().Execute(); err != nil {
		slog.Error("command failed", "error", err)
		os.Exit(1)
	}
}
```

# File tools.go

The file `./tools.go` should contain blank imports for go generate tools, like in this example:

```
//go:build tools
// +build tools

package main

// https://github.com/golang/go/wiki/Modules#how-can-i-track-tool-dependencies-for-a-module
import (
	_ "github.com/Khan/genqlient" // only when using graphql
	_ "github.com/a-h/templ/cmd/templ" // only when using templ
	_ "github.com/rebuy-de/rebuy-go-sdk/v10/cmd/buildutil" // always used
	_ "github.com/rebuy-de/rebuy-go-sdk/v10/cmd/packageutil" // only when building packages during CI
	_ "github.com/sqlc-dev/sqlc/cmd/sqlc" // only when using a database with sqlc
	_ "honnef.co/go/tools/cmd/staticcheck" // always used
)
```

# Tool packageutil

The tool `packageutil` creates distribution packages from Go binaries built with buildutil. It should be used after building with buildutil.

## Usage

```bash
# Build binaries first
./buildutil -x linux/amd64 -x darwin/amd64 -x windows/amd64

# Create compressed archives for all platforms
./packageutil --compressed dist/myapp-v*

# Create system packages (only for Linux binaries)
./packageutil --rpm --deb dist/myapp-v*-linux-*

# Upload to S3
./packageutil --compressed --s3-url s3://bucket/releases/ dist/myapp-v*
```

Package formats:
- `--compressed`: Creates .tgz for POSIX and .zip for Windows
- `--rpm`: Creates .rpm packages (Linux only)
- `--deb`: Creates .deb packages (Linux only)
- `--s3-url`: Uploads artifacts to S3

See `cmd/packageutil/README.md` for detailed documentation.

# File cmd/root.go

The file `./cmd/root.go` defines all subcommands for the project. Mandatory ones are `daemon` and `dev`, which start the server either in production mode or in dev mode for local testing.

The entry point is always NewRootCommand`, which looks like this:

```
func NewRootCommand() *cobra.Command {
	return cmdutil.New(
		"full-example", "A full example app for the rebuy-go-sdk.",
		cmdutil.WithLogVerboseFlag(),
		cmdutil.WithLogToGraylog(),
		cmdutil.WithVersionCommand(),
		cmdutil.WithVersionLog(slog.LevelDebug),

		cmdutil.WithSubCommand(
			cmdutil.New(
				"daemon", "Run the application as daemon",
				cmdutil.WithRunner(new(DaemonRunner)),
			)),

		cmdutil.WithSubCommand(cmdutil.New(
			"dev", "Run the application in local dev mode",
			cmdutil.WithRunner(new(DevRunner)),
		)),
	)
}
```

It might contain additional commands, but `daemon` and `dev` are mandatory. The `cmdutil.With*` options are also mandatory.

`cmdutil.WithLogToGraylog()` selects the log backend from command line flags. The application code is the same for both:

* `--gelf-address host:port`: logs go to Graylog.
* `--otel-endpoint host:port`: logs go to the OTLP gRPC endpoint of an OpenTelemetry collector (for example `otel-collector-cluster.default.svc.cluster.local:4317`), without TLS. `OTEL_SERVICE_NAME` and `OTEL_RESOURCE_ATTRIBUTES` override the default resource attributes.

The flags are mutually exclusive. Traces stay on DataDog and metrics stay on Prometheus.

A Runner looks like this:

```
type FooRunner struct {
    // contains fields that are targets fir binding command line flags in `Bind()`.
    myParameter string
}

func (r *FooRunner) Bind(cmd *cobra.Command) error {
    // binds flags
	cmd.PersistentFlags().StringVar(
		&r.myParameter, "my-parameter", "default",
		`This is an example flag to show how the binding works.`)

	return nil
}

func (r *FooRunner) Run(ctx context.Context, _ []string) error {
	c := dig.New() // dig always gets initialized in the beginning

	err := errors.Join(
		c.Provide(web.ProdFS), // web.DevFS for dev command
		c.Provide(webutil.AssetDefaultProd), // webutil.AssedDefaultDev for dev command
		c.Provide(func() *redis.Client {
			return redis.NewClient(&redis.Options{
				Addr: r.redisAddress,
			})
		}),
        // more environment-specific dependencies might be provided
	)
	if err != nil {
		return err
	}

	return RunServer(ctx, c) // a Runner always calls RunServer in cmd/server.go
}
```

# File cmd/server.go

The file `./cmd/server.go` always contains the single function RunServer that registers dependencies which are the same for all environments, registers HTTP handlers, registers workers and finally runs all workers with `runutil.RunProvidedWorkers`.

It looks similar to the example below. It is useful to group all `webutil.ProvideHandler` functions and all `runutil.ProvideWorker` functions.

**Important:** `runutil.RunProvidedWorkers` must always be the final `return` statement in `RunServer`, never inside `errors.Join`. It blocks until the application exits, so placing it inside `errors.Join` would prevent any subsequent entries from ever executing, silently dropping initialization errors.

```
func RunServer(ctx context.Context, c *dig.Container) error {
	err := errors.Join(
		c.Provide(templates.New),

		// Register HTTP handlers
		webutil.ProvideHandler(c, handlers.NewIndexHandler),
		webutil.ProvideHandler(c, handlers.NewHealthHandler),
		webutil.ProvideHandler(c, handlers.NewUsersHandler),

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
```

The `webutil.AuthMiddleware` injects a `webutil.AuthInfo` into the request
context, which is read with `webutil.AuthInfoFromRequest(r)`. Use
`info.HasRole("rebuy-tech")` for realm roles and
`info.HasResourceRole("dbreview", "approver")` for client roles. Roles come
from the OIDC userinfo endpoint, so the Keycloak role mappers need "Add to
userinfo" enabled. `webutil.DevAuthMiddleware` takes the selectable roles,
where `client:role` declares a resource role.

# File cmd/parameters.go and Vault

Secrets come from HashiCorp Vault through `pkg/vaultutil`. Only the `daemon`
command talks to Vault. The `dev` command never initializes Vault.

## Vault manager in cmd/root.go

The `DaemonRunner` binds `vaultutil.Params`, initializes the manager at the start
of `Run`, defers `Close` directly after `Init` and provides the manager to dig.
`Close` stops the token renewal and revokes the token. Without the `defer`, the
process can exit while the revocation is still in flight.

```go
type DaemonRunner struct {
	vault vaultutil.Params
	auth  AuthParams
	slack SlackParams
}

func (r *DaemonRunner) Bind(cmd *cobra.Command) error {
	r.vault.Bind(cmd)
	r.auth.Bind(cmd)
	r.slack.Bind(cmd)
	return nil
}

func (r *DaemonRunner) Run(ctx context.Context, _ []string) error {
	c := dig.New()

	manager, err := vaultutil.Init(ctx, r.vault)
	if err != nil {
		return fmt.Errorf("init vault: %w", err)
	}
	defer manager.Close()

	err = errors.Join(
		digutil.ProvideValue(c, manager),
		c.Provide(r.auth.ProvideProdMiddleware),
		c.Provide(r.slack.ProvideProdClient),
	)
	if err != nil {
		return err
	}

	return RunServer(ctx, c)
}

type DevRunner struct {
	slack SlackParams
}

func (r *DevRunner) Bind(cmd *cobra.Command) error {
	r.slack.Bind(cmd)
	return nil
}

func (r *DevRunner) Run(ctx context.Context, _ []string) error {
	c := dig.New()

	err := errors.Join(
		digutil.ProvideValue(c, webutil.DevAuthMiddleware("rebuy-tech")),
		c.Provide(r.slack.ProvideDevClient),
	)
	if err != nil {
		return err
	}

	return RunServer(ctx, c)
}
```

`vaultutil.Init` logs in with the Kubernetes service account. The role defaults
to the project name. For local tests against the real Vault, pass
`--vault-address` and `--vault-token`.

## Parameter types in cmd/parameters.go

`./cmd/parameters.go` contains one `XxxParams` type for each integration that
needs flags, secrets or both. Each type has:

- `Bind(cmd)` for the flags. Fallback values can be arguments, so `daemon` and
  `dev` can use different defaults.
- `ProvideProdXxx(manager *vaultutil.Manager, ...)` reads the secrets from Vault
  and returns the client. The `daemon` command uses it.
- `ProvideDevXxx(...)` returns the client without Vault. The `dev` command uses
  it.

The secret struct is an anonymous struct inside the provider, so each provider
reads only the keys it needs. The secret paths are constants at the top of the
file.

```go
const (
	GenericSecretPath   = "generic/data/my-project"
	TerraformSecretPath = "terraform/data/my-project"
)

type AuthParams struct {
	config webutil.AuthConfig
}

func (p *AuthParams) Bind(cmd *cobra.Command) {
	p.config.Bind(cmd)
}

func (p *AuthParams) ProvideProdMiddleware(ctx context.Context, manager *vaultutil.Manager) (webutil.AuthMiddleware, error) {
	secrets, err := vaultutil.DecodeSecret[webutil.AuthSecrets](manager, TerraformSecretPath)
	if err != nil {
		return nil, fmt.Errorf("decode auth secrets: %w", err)
	}

	config := p.config
	config.Secrets = secrets

	middleware, err := webutil.NewAuthMiddleware(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create auth middleware: %w", err)
	}

	return webutil.AuthMiddleware(middleware), nil
}

type SlackParams struct {
	apiURL string
}

func (p *SlackParams) Bind(cmd *cobra.Command) {
	cmd.PersistentFlags().StringVar(
		&p.apiURL, "slack-api-url", slack.APIURL,
		`URL of the Slack API.`)
}

func (p *SlackParams) ProvideProdClient(manager *vaultutil.Manager) (*slack.Client, error) {
	secrets, err := vaultutil.DecodeSecret[struct {
		Token string `vault:"slack-token"`
	}](manager, GenericSecretPath)
	if err != nil {
		return nil, fmt.Errorf("decode slack secrets: %w", err)
	}

	return slack.New(secrets.Token, slack.OptionAPIURL(p.apiURL)), nil
}

func (p *SlackParams) ProvideDevClient(ctx context.Context) (*slack.Client, error) {
	token := os.Getenv("SLACK_TOKEN")
	if token == "" {
		logutil.Get(ctx).Warn("disable Slack integration, because SLACK_TOKEN is not set")
		return nil, nil
	}

	return slack.New(token, slack.OptionAPIURL(p.apiURL)), nil
}
```

Rules:

- Secret paths:
  - `generic/data/<project>` contains secrets that people store by hand, e.g.
    API tokens.
  - `terraform/data/<project>` contains secrets that Terraform manages, e.g.
    database credentials and the OIDC client (`webutil.AuthSecrets`).
  - The `data/` segment is necessary, because both are KV v2 engines.
- Use the `vault:"key"` tag to map the Vault keys. Use `vault:",squash"` to
  embed a struct like `webutil.AuthSecrets` in a larger secret struct.
- Missing keys:
  - By default, `DecodeSecret` returns an error for a key that is missing in
    Vault. Use this default for all mandatory secrets.
  - Use `vaultutil.DecodeSecretWithNoErrorUnset()` only for optional
    integrations. If the values are empty, log a warning and return a `nil`
    client. Consumers must then handle the `nil` client.
- Dev secrets:
  - Dev providers read secrets from environment variables, not from flags.
    Flags show up in the shell history and `--help`.
  - If an environment variable is missing, disable the integration with a
    warning. Do not fail.
- Do not decode secrets in `Run` and do not put the secret values into dig.
  Provide the client that needs the secret.
- Do not read Vault with `manager.GetClient().Logical().Read` and do not copy
  `DecodeSecret` into the project. Use `vaultutil.DecodeSecret`.

## AWS credentials

`vaultutil` can get short-lived AWS credentials from the Vault AWS secrets
engine. Call `BindAWS` in addition to `Bind`. It adds `--vault-aws-engine-path`
(default `aws`) and `--vault-aws-role` (default is the project name).

```go
func (r *DaemonRunner) Bind(cmd *cobra.Command) error {
	r.vault.Bind(cmd)
	r.vault.BindAWS(cmd)
	return nil
}
```

`manager.AWSConfig(ctx)` returns an `*aws.Config` for `eu-west-1`. Its
credentials provider gets new credentials from Vault before the old ones
expire. Provide it from a `ProvideProd` function in `cmd/parameters.go`. The
`dev` command loads a local AWS profile with `config.LoadDefaultConfig`
instead.

The leases of the AWS credentials belong to the Vault token. `manager.Close()`
revokes the token and therefore also the credentials. Keep the manager open as
long as the AWS clients are in use.


# Package pkg/bll

The package `./pkg/bll` contains isolated packages, that do not need access to things like network or the OS. Also they are usually very well testable.

* A good example is `xff` that takes HTTP headers as input and outputs the real-ip.
* Another good example is `humanize` that takes an integer and returns a human readable version with K, M or G sufixes.
* A bad example is a redis client.


# Package pkg/dal

The package `./pkg/dal` contains wrapper packages that help accessing data from outside of the program. Usually that are HTTP clients.


# Package pkg/app

The package `./pkg/app` contains sub-packages that define the actual project logic. Most common ones are

- pkg/app/handlers — Contains all HTTP handlers.
- pkg/app/templates — Contains HTML templates.
- pkg/app/workers — Contains background workers.

There might be additional packages, but they need to be focused on a specific topic. For example something like `pkg/app/tasks`, which contains a bunch of different task implementations.

# Package pkg/app/workers

The package `./pkg/app/workers` contains all background workers. There is one worker perfile, but there might be subworkers in each worker.

The worker must be registered using `runutil.ProvideWorker` in `cmd/server.go`.

The worker must implement this interface:

```
type WorkerConfiger interface {
	Workers() []Worker
}
```

All files should follow this example:

```
package workers

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/logutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/runutil"
)

// DataSyncWorker is responsible for periodically syncing data
type DataSyncWorker struct {
	redisClient *redis.Client // this is an example dependency
}

// NewDataSyncWorker creates a new data sync worker
func NewDataSyncWorker(redisClient *redis.Client) *DataSyncWorker {
	return &DataSyncWorker{
		redisClient: redisClient,
	}
}

// Workers implements the runutil.WorkerConfiger interface
func (w *DataSyncWorker) Workers() []runutil.Worker {
	return []runutil.Worker{
		runutil.DeclarativeWorker{
			Name:   "DataSyncWorker",
			Worker: runutil.Repeat(5*time.Minute, runutil.JobFunc(w.syncData)),
		},
	}
}

// syncData performs the actual data synchronization
func (w *DataSyncWorker) syncData(ctx context.Context) error {
	logutil.Get(ctx).Info("Synchronizing data...")

	// Record the current time in Redis as our last sync
	_, err := w.redisClient.Set(ctx, "last_sync", time.Now().Format(time.RFC3339), 0).Result()
	if err != nil {
		return fmt.Errorf("failed to update last sync time: %w", err)
	}

	// Simulate some work
	time.Sleep(500 * time.Millisecond)

	// Update the counter in Redis
	_, err = w.redisClient.Incr(ctx, "sync_count").Result()
	if err != nil {
		return fmt.Errorf("failed to update sync counter: %w", err)
	}

	logutil.Get(ctx).Info("Data synchronization completed")
	return nil
}
```

## Distributed Repeating Workers

For multi-instance deployments, use `runutil.NewDistributedRepeat` to ensure only one instance executes a periodic task at a time. This uses a Redis-based lease with cooldown that acts as a distributed lock:

```
func (w *DataSyncWorker) Workers() []runutil.Worker {
	return []runutil.Worker{
		runutil.DeclarativeWorker{
			Name:   "DataSyncWorker",
			Worker: runutil.NewDistributedRepeat(
				w.redisClient,
				"data-sync-lock",
				5*time.Minute,
				runutil.JobFunc(w.syncData),
			),
		},
	}
}
```

The lease gets automatically refreshed during job execution to prevent lock expiry for long-running tasks.

## Retry vs RetryJob

Use `runutil.RetryJob` to retry a `Job` and `runutil.Retry` to retry a `Worker`. When using `DistributedRepeat`, always use `RetryJob` to wrap the job **before** passing it to `NewDistributedRepeat`. This ensures retries happen while still holding the distributed lock. Using `DeclarativeWorker.Retry` (which wraps the entire worker) with a `DistributedRepeat` is likely a bug — the lock gets released on failure and the backoff runs without holding it, allowing another instance to grab the lock during the wait.

```
// Correct: retry inside the distributed lock
runutil.DeclarativeWorker{
	Name: "DataSyncWorker",
	Worker: runutil.NewDistributedRepeat(
		w.redisClient, "data-sync-lock", 5*time.Minute,
		runutil.RetryJob(
			runutil.JobFunc(w.syncData),
			runutil.ExponentialBackoff{Initial: time.Minute, Max: 5 * time.Minute},
		),
	),
}
```

# Package pkg/app/handlers

The package `./pkg/app/handlers` contains all HTTP handlers. There is one handler per file and one handler might handle multiple routes.

The handler must be registered using `webutil.ProvideHandler` in `cmd/server.go`.

The handler must implement this interface:

```
type Handler interface {
	Register(chi.Router)
}
```

All files should follow this example:

```
package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/app/templates"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
)

// IndexHandler handles the home page
type IndexHandler struct {
	viewer *templates.Viewer
}

// NewIndexHandler creates a new index handler
func NewIndexHandler(
	viewer *templates.Viewer,
) *IndexHandler {
	return &IndexHandler{
		viewer: viewer,
	}
}

// Register registers the handler's routes
func (h *IndexHandler) Register(r chi.Router) {
	r.Get("/", webutil.WrapView(h.handleIndex)) // the path is always the full path
    // might contain additional routes
}

func (h *IndexHandler) handleIndex(r *http.Request) webutil.Response {
	return templates.View(http.StatusOK, h.viewer.WithRequest(r).HomePage())
}
```

# Package pkg/app/templates

When using templ as template engine, the package `./pkg/app/templates` looks like described here.

The file `./pkg/app/templates/view.go` always looks like this:

```
package templates

import (
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/logutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
)

//go:generate go run github.com/a-h/templ/cmd/templ generate
//go:generate go run github.com/a-h/templ/cmd/templ fmt .

type Viewer struct {
	assetPathPrefix webutil.AssetPathPrefix
    // All values that are needed by the templates and are provided by dig should go here.
}

type RequestAwareViewer struct {
	*Viewer
	request *http.Request
    // Should only contain fields that change between requests. Everything else should be injected into the Viewer.
}

func New(
	assetPathPrefix webutil.AssetPathPrefix,
) *Viewer {
	return &Viewer{
		assetPathPrefix: assetPathPrefix,
	}
}

func (v *Viewer) assetPath(path string) string {
	return fmt.Sprintf("/assets/%v%v", v.assetPathPrefix, path)
}

func (v *Viewer) WithRequest(r *http.Request) *RequestAwareViewer {
	return &RequestAwareViewer{
		Viewer:  v,
		request: r,
	}
}

func View(status int, node templ.Component) webutil.Response {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)

		err := node.Render(r.Context(), w)
		if err != nil {
			logutil.Get(r.Context()).Error("failed to render templ component", "error", err)
		}
	}
}
```

The `RequestAwareViewer` is only needed, when a component accessed request data, like auth information. If that is not the case the `Viewer` is enough, but it is fine to always use the `RequestAwareViewer`.

The `RequestAwareViewer` can be called like this from a handler:

```
return templates.View(http.StatusOK,
	h.viewer.WithRequest(r).APIKeyPage(apikeys))
```

An example component could look like this:

```
templ (v *RequestAwareViewer) APIKeyPage(apikeys []sqlc.Apikey) {
	@v.page("API Keys") {
		<ul>
			for _, key := range apikeys {
				<li>{ key }</li>
			}
		</ul>
	}
}
```

It is advised to have the file `./pkg/app/templates/page.go` to have a base layout that looks like this:

```
templ (v *RequestAwareViewer) base(title string) {
	<!DOCTYPE html>
	<html lang="en">
		<head>
			<meta charset="UTF-8"/>
			<meta name="viewport" content="width=device-width, initial-scale=1.0"/>
			<title>{ title }</title>
			<link rel="icon" type="image/svg+xml" href={ v.assetPath("/favicon.svg") }/>
			<link rel="stylesheet" href={ v.assetPath("/index.css") }/>
			<script src={ v.assetPath("/index.js") }></script>
			<script src={ v.assetPath("/hyperscript.org/dist/_hyperscript.min.js") }></script>
			<script src={ v.assetPath("/hyperscript.org/dist/template.js") }></script>
			<script src={ v.assetPath("/htmx.org/dist/htmx.min.js") }></script>
			<script src={ v.assetPath("/idiomorph/dist/idiomorph-ext.min.js") }></script>
		</head>
		<body hx-ext="morph">
			<nav class="navbar" role="navigation" aria-label="main navigation">
				<div class="navbar-brand">
					<a class="navbar-item" href="/">
						<img src={ v.assetPath("/favicon.svg") } width="28" height="28" class="mr-3"/>
						<strong>LLM Gateway</strong>
					</a>
				</div>
				<div class="navbar-menu">
					<div class="navbar-start"></div>
					<div class="navbar-end">
						@v.authComponent()
						<div class="navbar-item">
							<button _="on click send ry:toggleTheme to <html/>">
								<i class="fa-solid fa-circle-half-stroke"></i>
							</button>
						</div>
					</div>
				</div>
			</nav>
			<section class="section">
				<div class="container-fluid">
					{ children... }
				</div>
			</section>
		</body>
	</html>
}

templ (v *RequestAwareViewer) page(title string) {
	// Store the title in the viewer
	// v.currentTitle = title - done in WithRequestPage
	@v.base(title) {
		{ children... }
	}
}
```

# Package pkg/pgutil

The package `./pkg/pgutil` provides utilities for PostgreSQL database operations and is the recommended way to handle database connections and migrations.

## Integration with Dependency Injection

The recommended way to use `pgutil` is through dependency injection in `cmd/root.go` and `cmd/server.go`:

In `cmd/root.go`, provide the database URI:

```go
func (r *DaemonRunner) Run(ctx context.Context, _ []string) error {
	c := dig.New()

	err := errors.Join(
		digutil.ProvideValue[pgutil.URI](c, "postgres://postgres:postgres@localhost/postgres?sslmode=disable"),
		digutil.ProvideValue[pgutil.EnableTracing](c, true), // optional: enable tracing
		// ... other dependencies
	)
	if err != nil {
		return err
	}

	return RunServer(ctx, c)
}
```

In `cmd/server.go`, configure the database pool and run migrations:

```go
func RunServer(ctx context.Context, c *dig.Container) error {
	err := errors.Join(
		// Provide the context to the container
		digutil.ProvideValue[context.Context](c, ctx),

		// Configure Database
		digutil.ProvideValue[pgutil.Schema](c, "my_schema"),
		digutil.ProvideValue[pgutil.MigrationFS](c, pgutil.MigrationFS(sqlc.MigrationsFS)),
		c.Provide(pgutil.NewPool, dig.As(new(sqlc.DBTX))),
		c.Provide(sqlc.New),
		c.Invoke(pgutil.Migrate), // runs migrations on startup

		// ... other dependencies
	)
	if err != nil {
		return err
	}

	return runutil.RunProvidedWorkers(ctx, c)
}
```

## Migrations

The migration system supports two types of migration files:

1. **Versioned migrations**: `DDDD_$title.up.sql` - Run once in sequential order
2. **Repeatable migrations**: `R__$title.sql` - Run every time (for views, functions, demo data)

Repeatable migrations are useful for:
- Creating/updating database views
- Defining stored procedures and functions
- Loading reference/demo data

All objects a migration creates or reads must carry the schema prefix, e.g. `create table my_schema.users (...)`. `pgutil.NewPool` and `pgutil.Migrate` pin `search_path` to the `pgutil.Schema` value, but that exists only so golang-migrate finds its own `schema_migrations` bookkeeping table. Nothing else may depend on it — see *Fully-qualified table names* in the pkg/dal/sqlc section.

## Transactions

Use `pgutil.Tx` for transaction handling. It begins a transaction on the pool, commits on a nil return, rolls back otherwise:

```go
err := pgutil.Tx(ctx, pool, func(tx pgx.Tx) error {
	qtx := queries.WithTx(tx)
	// Transactional operations on qtx
	return nil
})
```

For operations that need a dedicated connection (advisory locks, `LISTEN`/`NOTIFY`, session-scoped settings), use `pgutil.Hijack(ctx, pool) (*pgx.Conn, func(), error)`. The returned closer must be called to release the connection back to the pool.

### External calls inside transactions

`pgutil.Tx` holds a pooled connection until commit or rollback. External HTTP/gRPC calls (e.g. GitHub, Slack, Datadog) made inside the closure block that connection for the full duration of the call and risk pool starvation under load. A failure or timeout in the external call also forces a rollback that discards DB writes the surrounding code may already have logged or returned to a caller.

Pattern: do the DB writes inside `pgutil.Tx`, then enqueue a follow-up river job via `riverutil.Insert` (see the riverutil section) for the external call. The job inherits durability and retries, and the connection is released as soon as the tx commits.

Idempotent reads that gate the write (existence checks, lookups) are acceptable inside the tx, but should be commented to explain why the network call is being held.

### `context.WithoutCancel`

Use `context.WithoutCancel` only when a write must complete *after* the parent context is cancelled — e.g. shutdown bookkeeping that should run after a SIGTERM-cancelled HTTP handler returns. Do not use it to "make the transaction work": dropping cancellation means a stuck query holds a pool connection indefinitely.

Inside a river `Work` method, never wrap the ctx that River passes in. River already manages job timeouts and propagates cancellation through that ctx.

Every `context.WithoutCancel` call site should carry a one-line comment explaining why cancellation is being dropped — otherwise the next reader cannot tell deliberate use from accidental use.

# Package pkg/riverutil

The package `./pkg/riverutil` integrates [River](https://riverqueue.com), a Postgres-backed job queue, with the SDK's dependency injection, structured logging, and observability. It builds on `pgutil`'s pool, applies DataDog OpenTelemetry tracing and `logutil` middleware automatically, and exposes a Prometheus metric `rebuy_go_sdk_river_failing_jobs` for jobs that have failed more than five times. Workers register themselves with the dig container, so adding a new job type is a single line in `cmd/server.go`.

## Integration with Dependency Injection

In `cmd/server.go`, provide the client, run River's migrations, register each worker, and start the client. `runutil.RunProvidedWorkers` does **not** start the river client automatically — it must be invoked explicitly:

```go
err := errors.Join(
	// ... pgutil setup above ...

	c.Provide(riverutil.NewRiverClient),
	c.Invoke(riverutil.Migrate),

	// Register workers (each implements riverutil.Configer):
	riverutil.Provide(c, workers.NewFetchProjects),
	riverutil.Provide(c, workers.NewFetchUser),

	// Optional: mount the River UI at /riverui/
	webutil.ProvideHandler(c, riverutil.NewHandler),

	// Start the river client. runutil.RunProvidedWorkers does not pick
	// this up automatically — it must be invoked explicitly.
	c.Invoke(func(ctx context.Context, client *river.Client[pgx.Tx]) error {
		return client.Start(ctx)
	}),
)
```

`NewRiverClient` pulls `*pgxpool.Pool`, `*ddotel.TracerProvider`, and the `river_configer` dig group from the container. Tracing is skipped when no `TracerProvider` is provided.

The provider is built in the `DaemonRunner` (the production runner in `cmd/root.go`) and registered into dig in a single step. Use `instutil.InitOtelTracer`, which builds the provider with the standard rebuy options and enables outbound HTTP client tracing. Do not also call `tracer.Start` / `tracer.Stop` (or the deprecated `instutil.InitDefaultTracer`) separately — `ddotel.NewTracerProvider` calls `tracer.Start` internally, so a second call discards the config and drops all spans. Shut the provider down on exit:

```go
provider := instutil.InitOtelTracer()
defer func() { _ = provider.Shutdown() }()

digutil.ProvideValue[*ddotel.TracerProvider](c, provider)
```

Use the explicit type parameter on `digutil.ProvideValue` so the dig type is visible at the call site. The `DevRunner` mirrors the same shape but opts out of tracing with `digutil.ProvideValue[*ddotel.TracerProvider](c, nil)`, which `NewRiverClient` treats as "tracing disabled".

## Defining Workers

Workers live in `./pkg/app/river_workers`, one per file (matching the convention for in-process workers). Each worker defines an args struct with a `Kind()` method, embeds `river.WorkerDefaults` for default lifecycle hooks, registers itself in `Config(*river.Config) error`, and implements `Work`:

```go
type FetchProjectsArgs struct{}

func (FetchProjectsArgs) Kind() string { return "fetch_projects" }

type FetchProjects struct {
	river.WorkerDefaults[FetchProjectsArgs]
	pool *pgxpool.Pool
}

func NewFetchProjects(pool *pgxpool.Pool) *FetchProjects {
	return &FetchProjects{pool: pool}
}

func (w *FetchProjects) Config(config *river.Config) error {
	river.AddWorker(config.Workers, w)
	return nil
}

func (w *FetchProjects) Work(ctx context.Context, job *river.Job[FetchProjectsArgs]) error {
	return pgutil.Tx(ctx, w.pool, func(tx pgx.Tx) error {
		// do work, then enqueue a follow-up job in the same transaction:
		return riverutil.Insert(ctx, tx, FetchUserArgs{ID: "..."}, &river.InsertOpts{
			UniqueOpts: riverutil.UniqueOptsByArgs,
		})
	})
}
```

**Args fields must have JSON tags.** River computes a job's `unique_key` by JSON-serializing the Args struct. Fields without tags are not reliably included in the unique key, so deduplication via `UniqueOpts` silently misbehaves. Always tag every field:

```go
// CORRECT — fields included in unique_key
type ProcessAlertEventArgs struct {
	AlertEventID uuid.UUID `json:"alert_event_id"`
}

// WRONG — unique_key may not include the field correctly
type ProcessAlertEventArgs struct {
	AlertEventID uuid.UUID
}
```

Most workers are triggered by inserts from handlers or other workers. For workers that should also run on a schedule, append a `PeriodicJob` in `Config`:

```go
config.PeriodicJobs = append(config.PeriodicJobs, river.NewPeriodicJob(
	river.PeriodicInterval(time.Hour),
	func() (river.JobArgs, *river.InsertOpts) { return FetchProjectsArgs{}, nil },
	&river.PeriodicJobOpts{RunOnStart: true},
))
```

Periodic jobs can back up if the worker is slow or the service was down. The job's `ScheduledAt` may then be far behind real time, and running it would produce stale work. Cancel the job at the top of `Work` instead of executing it:

```go
func (w *FetchProjects) Work(ctx context.Context, job *river.Job[FetchProjectsArgs]) error {
	if time.Since(job.JobRow.ScheduledAt) > FetchInterval {
		return river.JobCancel(fmt.Errorf("skipping stale job"))
	}
	// ...
}
```

## Work Method Style

Most workers need DB access. The default style is a plain `Work(ctx, job)` that opens a transaction with `pgutil.Tx` so DB writes and any follow-up `riverutil.Insert` calls commit atomically:

```go
func (w *Worker) Work(ctx context.Context, job *river.Job[Args]) error {
	return pgutil.Tx(ctx, w.pool, func(tx pgx.Tx) error {
		// transactional work using tx
		return nil
	})
}
```

Workers that do not touch the database can implement `Work` directly without a transaction.

For workers that should always run inside a transaction, the SDK does **not** ship a wrapper. Each project owns its own `pkg/dal/sqlc/tx.go` that wires the SDK primitives (`pgutil.Tx`, `riverutil.Insert`) into a `*sqlc.DB` / `*sqlc.Tx` / `RiverTxWorkFunc` triple. The reason is ergonomics: a project-local `*sqlc.Tx` can embed the generated `*Queries`, so worker bodies read `qtx.UpdateThing(ctx, id)` instead of `queries.WithTx(tx).UpdateThing(ctx, id)`. The SDK would have to take `pgx.Tx`, which loses that property at every call site.

To keep the three projects converging on the same shape, copy the canonical `pkg/dal/sqlc/tx.go` below. Deviations (extra accessors, hooks) should be intentional and reviewed:

```go
package sqlc

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/pgutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

type DB struct {
	*Queries
	pool *pgxpool.Pool
}

func NewDB(pool *pgxpool.Pool) *DB {
	return &DB{pool: pool, Queries: New(pool)}
}

type Tx struct {
	*Queries
	tx pgx.Tx
}

// Tx exposes the underlying pgx.Tx so callers can pass it to
// riverutil.Insert (or any other helper that needs the raw tx).
func (t *Tx) Tx() pgx.Tx { return t.tx }

func (db *DB) Tx(ctx context.Context, fn func(*Tx) error) error {
	return pgutil.Tx(ctx, db.pool, func(tx pgx.Tx) error {
		return fn(&Tx{Queries: db.WithTx(tx), tx: tx})
	})
}

// RiverTxWorkFunc wraps fn so each invocation runs inside db.Tx and the
// job-completion row commits in the same transaction as fn's DB writes.
// Returning river.JobCancel, river.JobSnooze, or any other error from fn
// skips completion and rolls the transaction back.
func RiverTxWorkFunc[T river.JobArgs](
	db *DB,
	fn func(context.Context, *Tx, *river.Job[T]) error,
) river.Worker[T] {
	return river.WorkFunc(func(ctx context.Context, job *river.Job[T]) error {
		return db.Tx(ctx, func(qtx *Tx) error {
			err := fn(ctx, qtx, job)
			if err != nil {
				return err
			}
			_, err = river.JobCompleteTx[*riverpgxv5.Driver](ctx, qtx.Tx(), job)
			return err
		})
	})
}
```

Worker usage — the call site demonstrates the ergonomic win:

```go
func (w *ProcessThing) Config(config *river.Config) error {
	river.AddWorker(config.Workers, sqlc.RiverTxWorkFunc(w.db, w.work))
	return nil
}

func (w *ProcessThing) work(ctx context.Context, qtx *sqlc.Tx, job *river.Job[ProcessThingArgs]) error {
	err := qtx.UpdateThing(ctx, job.Args.ID) // qtx embeds *Queries directly
	if err != nil {
		return err
	}
	return riverutil.Insert(ctx, qtx.Tx(), FollowupArgs{ID: job.Args.ID}, &river.InsertOpts{
		UniqueOpts: riverutil.UniqueOptsByArgs,
	})
}
```

`JobCompleteTx` semantics worth knowing:

- The completion row is written only on a `nil` return from `fn`. Returning `river.JobCancel`, `river.JobSnooze`, or any other error skips completion and rolls the transaction back. The cancel/snooze signal still reaches River because it is propagated through the returned error.
- `JobCompleteTx` is one additional DB write per job. High-throughput workers should be aware; for most workloads the atomicity guarantee is worth it.
- Retry policy is unchanged. River drives retries off the returned error, which is upstream of the completion write.
- If the surrounding transaction commit fails *after* `JobCompleteTx` has written its row (rare, but possible — e.g. server crash between the row write and the commit ack), the job stays in `running` and River recovers it via the leadership/heartbeat mechanism. Not a bug, but counterintuitive.

**Error handling inside Work methods:**

- Use `errors.Is(err, pgx.ErrNoRows)` to detect missing rows; do not compare with `==`.
- Wrap returned errors with context: `fmt.Errorf("fetch project %s: %w", id, err)`. River logs and retries based on the returned error, so the wrapper context shows up in failure traces.

## Enqueueing Jobs

**Default rule:** every `Insert` uses `UniqueOpts: riverutil.UniqueOptsByArgs` unless you have a specific reason not to.

Without uniqueness, a flapping upstream worker that retries on error can flood the jobs table with duplicates of the same args, and the table grows unbounded. `UniqueOptsByArgs` deduplicates by JSON-serialized args across all active states.

**Why `riverutil.UniqueOptsByArgs` instead of `river.UniqueOpts{ByArgs: true}`:** River's stock `ByState` includes `Completed`, which means a job with the same args cannot be re-inserted after it finishes. That breaks pipelines that need to re-run on a state change — e.g. an alert pipeline where `ProcessAlertEventArgs` runs once when the alert is created (and completes), and then needs to run again with the same args when the alert resolves so the Slack message can be updated. `riverutil.UniqueOptsByArgs` excludes `Completed` from `ByState` so re-insertion after completion works.

**When to skip `UniqueOpts`:** only when multiple identical jobs are intentional. Add an inline comment explaining why uniqueness is not required.

From inside a `Work` method or anywhere that already holds a `pgx.Tx`, use `riverutil.Insert`. It pulls the river client from the context and inserts the job in the same transaction, so the enqueue commits atomically with the surrounding work:

```go
err := pgutil.Tx(ctx, pool, func(tx pgx.Tx) error {
	// ... other transactional work ...
	return riverutil.Insert(ctx, tx, MyArgs{...}, &river.InsertOpts{
		UniqueOpts: riverutil.UniqueOptsByArgs,
	})
})
```

From an HTTP handler or other code path without a transaction, inject `*river.Client[pgx.Tx]` and call its `Insert` directly:

```go
_, err := h.riverClient.Insert(ctx, MyArgs{...}, &river.InsertOpts{
	UniqueOpts: riverutil.UniqueOptsByArgs,
})
```

**Delayed jobs:** use `ScheduleIn` in `river.InsertOpts` to stagger or rate-limit follow-up work:

```go
err := riverutil.Insert(ctx, tx, MyArgs{...}, &river.InsertOpts{
	UniqueOpts: riverutil.UniqueOptsByArgs,
	ScheduleIn: 30 * time.Second,
})
```

## River UI

Register `riverutil.NewHandler` like any other web handler to expose the River UI at `/riverui/` on the application's chi router:

```go
webutil.ProvideHandler(c, riverutil.NewHandler),
```

## Migrations

River's tables (`river_job`, `river_leader`, `river_migration`, ...) live in the **app schema** — the same `pgutil.Schema` the application's own tables use. Run River's built-in migrations on startup, after `pgutil.Migrate`:

```go
c.Invoke(riverutil.Migrate),
```

`riverutil` names that schema explicitly instead of relying on `search_path`: `NewRiverClient` sets `river.Config.Schema` and `Migrate` sets `rivermigrate.Config.Schema`, both from the injected `pgutil.Schema`. A worker's `Config(*river.Config)` runs after that and can override it, but there is no reason to.

# Package pkg/mcputil

The package `./pkg/mcputil` serves an [MCP](https://modelcontextprotocol.io) server at `/mcp`, using the [official Go library](https://github.com/modelcontextprotocol/go-sdk). It uses stateless Streamable HTTP, so it works with several replicas. Each tool call is logged with tool name, user, duration and error, but without arguments.

## Integration with Dependency Injection

In `cmd/server.go`, describe the server, register the tools and mount the handler:

```go
digutil.ProvideValue(c, mcputil.Info{Name: "my-app", Title: "My App", Instructions: mcptools.Instructions}),
mcputil.Provide(c, mcptools.NewListUsers),
webutil.ProvideHandler(c, mcputil.NewHandler),
```

`Name` is mandatory. The server does not start without it.

## Authentication

`mcputil.Auth` is mandatory. The server does not start without it. Provide it in the runners in `cmd/root.go`:

- `mcputil.NewAuth(ctx, mcputil.AuthConfig{...})` accepts Keycloak access tokens with the configured audience and role. It also serves the OAuth metadata, so that clients find the login.
- `mcputil.DevAuth("client:role")` accepts only the token `dev`. Use it only in the `DevRunner`.
- `mcputil.NoAuth()` lets everybody use the server.

A role in the form `client:role` is a resource role, everything else is a realm role. Tools get the user with `webutil.AuthInfoFromContext(ctx)`.

## Defining Tools

Tools live in `./pkg/app/mcptools`, one per file, like river workers. Each tool is a separate type that implements `mcputil.Configer`. Put helpers that several tools need into `mcptools.go`:

```go
func (t *ListUsers) Config(server *mcp.Server) error {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_users",
		Description: "List all users.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, t.call)

	return nil
}

func (t *ListUsers) call(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ListUsersOutput, error) {
	// ...
}
```

- Tool names must be unique in the whole application. The library silently replaces a tool with the same name.
- Return separate output types and not the SQLC models, to keep the output compact and stable.
- The client sees the error text of a tool.

# Package pkg/dal/sqlc

The package `./pkg/dal/sqlc` contains all SQL queries, when using SQLC.

SQL queries are stored in files with the name pattern `query_$table.sql`. SQLC reads those files and writes Go code in `query_$table.sql.go`. The command for this is `go run github.com/sqlc-dev/sqlc/cmd/sqlc generate`, which gets executed by `go generate`.

## Fully-qualified table names

Every table, view and function reference carries the application schema prefix — in the query files and in the migration files that define them. The prefix is the value the project provides as `pgutil.Schema`:

```sql
-- name: ListUsers :many
select * from full_example.users
order by created_at desc;
```

`pgutil.NewPool` pins `search_path` to that schema, so an unqualified name would also resolve. Do not rely on it. An unqualified query means a different table depending on which connection runs it, it cannot be pasted into `psql`, Grafana or a migration unchanged, and it cannot join across schemas. The same rule applies to hand-written SQL in Go (`pool.Query`, Prometheus collectors, `pgutil.Hijack` users).

Two consequences for SQLC:

- SQLC derives model struct names from the qualified name, so `users` in schema `full_example` becomes `FullExampleUser`. See `examples/full/pkg/dal/sqlc/gen_models.go`.
- To keep short Go names, map the singularized qualified name back in the `rename:` block of `sqlc.yaml`:

  ```yaml
  rename:
    full_example_user: User
  ```

SQLC builds its catalog from the migration files, so a query can only name a schema that the migrations actually create. Migrations must therefore start with `create schema if not exists $schema;` and prefix every object they define.

The file `./pkg/dal/sqlc/sqlc.go` should always look close like this:

```go
package sqlc

import (
	"embed"
)

//go:generate go run github.com/sqlc-dev/sqlc/cmd/sqlc generate

//go:embed migrations/*.sql
var MigrationsFS embed.FS
```

Note: When using `pgutil` with dependency injection (as shown in the pkg/pgutil section), you don't need manual `NewQueries` or `Migrate` functions. The `pgutil.NewPool` and `pgutil.Migrate` functions handle this through the dig container.

Transaction handling does not require a custom `tx.go` wrapper in this package anymore. Use `pgutil.Tx(ctx, pool, func(tx pgx.Tx) error { ... })` together with the sqlc-generated `Queries.WithTx(tx)` method (see the pkg/pgutil section above). For connection-scoped operations use `pgutil.Hijack(ctx, pool)`.

The file `./pkg/dal/sqlc/sqlc.yaml` configures code generation and looks like this:

```
version: 2
sql:
  - engine: "postgresql"
    schema: "migrations/"
    queries: "."
    gen:
      go:
        package: "sqlc"
        out: "."
        sql_package: "pgx/v5"

        emit_json_tags: true
        emit_pointers_for_null_types: true
        emit_db_tags: true

        output_db_file_name: gen_db.go
        output_models_file_name: gen_models.go

        json_tags_case_style: camel

        # rename contains an object with a mapping from postgres identifiers to Go identifiers.
        # The mapping is done by sqlc and only needs an entry here, if the auto generated one is wrong. This is mostly the case for wrong initialisms.
        rename:
          my_example_uid: MyExampleUID # example

        # overrides specifies to which Go type a database entry gets deserialized to.
        overrides:
          # UUIDs should always be deserialized the Google UUID package.
          - db_type: "uuid"
            go_type:
              import: "github.com/google/uuid"
              package: "uuid"
              type: "UUID"
          - db_type: "uuid"
            nullable: true
            go_type:
                import: "github.com/google/uuid"
                package: "uuid"
                type: "NullUUID"

          # Timestamps should always be deserialized to native Go times.
          - db_type: "timestamptz"
            go_type:
              import: "time"
              type: "Time"
          - db_type: "timestamptz"
            nullable: true
            go_type:
              import: "time"
              type: "Time"
              pointer: true

          # there might be other project-specific entries
```

The directory `./pkg/dal/sqlc/migrations` contains two types of migration scripts:

1. **Versioned migrations**: `DDDD_$title.up.sql` - Run once in sequential order
   - DDDD is a number with 0 padding
   - $title is a short title of the migration step
   - Example: `0001_initial_schema.up.sql`

2. **Repeatable migrations**: `R__$title.sql` - Run every time migrations are executed
   - Useful for views, stored procedures, and demo data
   - Example: `R__user_stats_view.sql`, `R__demo_data.sql`

# Pakage web

The package `./web` contains all web assets that get delivered to the browser. It supports dependency management by Yarn.

The file `./web/web.go` is the interface to other Go packages and must look like this:

```
package web

import (
	"embed"
	"io/fs"
	"os"

	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
)

//go:generate yarn install
//go:generate yarn build

//go:embed all:dist/*
var embedded embed.FS

func DevFS() webutil.AssetFS {
	return os.DirFS("web/dist")
}

func ProdFS() webutil.AssetFS {
	result, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}

	return result
}
```

The file `./web/esbuild.config.mjs` contains the build script and looks like this:

```
import * as esbuild from 'esbuild'
import fs from 'node:fs'

await esbuild.build({
  entryPoints: [
     'src/index.js', 'src/index.css',
  ],
  bundle: true,
  minify: true,
  sourcemap: true,
  outdir: 'dist/',
  format: 'esm',
  loader: {
    '.woff2': 'file',
    '.ttf': 'file'
  },
})

fs.cpSync('src/www', 'dist', {recursive: true});

// The HTMX stuff does not deal well with ESM bundling. It is not needed tho,
// therefore we copy the assets manually and link them directly in the <head>.
const scripts = [
  'hyperscript.org/dist/_hyperscript.min.js',
  'hyperscript.org/dist/template.js',
  'htmx.org/dist/htmx.min.js',
  'idiomorph/dist/idiomorph-ext.min.js',
];

scripts.forEach((file) => {
    fs.cpSync(`node_modules/${file}`, `dist/${file}`, {recursive: true});
});
```

The `scripts` array only needs to contain files, that are actually used in any HTML `<head>`. The remaining code above should follow the example closely.

The file `./web/package.json` describes the needed dependencies and looks like this, where the actual dependencies might be different:

```
{
  "name": "project-name",
  "version": "1.0.0",
  "packageManager": "yarn@4.7.0",
  "private": true,
  "dependencies": {
    "@fortawesome/fontawesome-free": "^6.7.2",
    "bulma": "^1.0.4",
    "htmx.org": "^2.0.4",
    "hyperscript.org": "^0.9.14",
    "idiomorph": "^0.7.3"
  },
  "devDependencies": {
    "esbuild": "^0.25.4",
    "nodemon": "^3.1.10"
  },
  "scripts": {
    "build": "node esbuild.config.mjs"
  }
}
```
