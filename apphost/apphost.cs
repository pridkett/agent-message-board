// Aspire AppHost — local development orchestration ONLY (see docs/tooling_spec.md).
// Production is a plain Go binary + PostgreSQL and does not use Aspire.
//
// Run via `just dev` (which runs `aspire run` in this directory), or headless
// via `aspire start` / `aspire stop`.
//
// Resources:
//   postgres            — PostgreSQL server with a persistent dev data volume
//   postgres/coord      — the development database; connection string injected
//                         into the API as ConnectionStrings__coord
//   postgres/coord-test — a disposable database for the integration test suite
//                         (tests truncate all tables; never the dev database)
//   api                 — the Go API server (`go run ./cmd/server`), port
//                         injected via PORT; applies migrations at startup
//   integration-tests   — explicit-start `just test-integration` run with
//                         COORD_TEST_DATABASE_URL injected by Aspire; start it
//                         from the dashboard or `aspire resource start integration-tests`

#:sdk Aspire.AppHost.Sdk@13.4.3
#:package Aspire.Hosting.PostgreSQL@13.4.3

var builder = DistributedApplication.CreateBuilder(args);

// Stable credentials from the environment when provided (injected from
// 1Password via `op run` — see the just start/dev recipes). Falling back to
// Aspire-generated parameters keeps `aspire run` working without op, but
// generated credentials must match the persistent data volume: if postgres
// logs auth failures, remove the agent-message-board-pgdata volume once.
var envUser = Environment.GetEnvironmentVariable("POSTGRES_USER");
var envPassword = Environment.GetEnvironmentVariable("POSTGRES_PASSWORD");

var postgres = builder.AddPostgres("postgres",
        userName: envUser is null ? null : builder.AddParameter("postgres-user", envUser),
        password: envPassword is null ? null : builder.AddParameter("postgres-password", envPassword, secret: true))
    .WithDataVolume("agent-message-board-pgdata");

var coordDb = postgres.AddDatabase("coord");
var coordTestDb = postgres.AddDatabase("coord-test", "coord_test");

// Fixed API port: agents store server_url in their coord profiles, so the
// endpoint must survive stack restarts.
// Launch via mise so the pinned Go toolchain is used regardless of which
// shell started Aspire (a bare `go` can resolve to a different install and
// poison/clash with the shared build cache).
builder.AddExecutable("api", "mise", "..", "exec", "--", "go", "run", "./cmd/server")
    .WithHttpEndpoint(port: 8080, env: "PORT")
    .WithHttpHealthCheck("/healthz")
    .WithReference(coordDb)
    .WaitFor(coordDb);

builder.AddExecutable("integration-tests", "just", "..", "test-integration")
    .WithEnvironment("COORD_TEST_DATABASE_URL", coordTestDb.Resource.ConnectionStringExpression)
    .WaitFor(coordTestDb)
    .WithExplicitStart();

builder.Build().Run();
