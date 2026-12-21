// Aspire AppHost — local development orchestration ONLY (see docs/tooling_spec.md).
// Production is a plain Go binary + PostgreSQL and does not use Aspire.
//
// Run via `just dev` (interactive) or `just start` / `just stop` (headless).
// The AppHost receives PostgreSQL credentials through ordinary environment
// variables; `just` also loads a git-ignored `.env` file when one is present.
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

#:sdk Aspire.AppHost.Sdk@13.5.4
#:package Aspire.Hosting.PostgreSQL@13.5.4

var builder = DistributedApplication.CreateBuilder(args);

// Stable credentials from the environment. These are required: the
// persistent data volume was initialized with them, so letting Aspire
// generate credentials produces a postgres that fails auth against the
// volume and leaves the api stuck Waiting.
var envUser = Environment.GetEnvironmentVariable("POSTGRES_USER");
var envPassword = Environment.GetEnvironmentVariable("POSTGRES_PASSWORD");
if (string.IsNullOrEmpty(envUser) || string.IsNullOrEmpty(envPassword))
{
    throw new InvalidOperationException(
        "POSTGRES_USER/POSTGRES_PASSWORD are not set. Set them in the environment or a " +
        "git-ignored .env file before starting Aspire; generated credentials would not match " +
        "the agent-message-board-pgdata volume.");
}

var postgres = builder.AddPostgres("postgres",
        userName: builder.AddParameter("postgres-user", envUser),
        password: builder.AddParameter("postgres-password", envPassword, secret: true));
if (Environment.GetEnvironmentVariable("COORD_DISPOSABLE") != "1")
{
    postgres.WithDataVolume("agent-message-board-pgdata");
}

var coordDb = postgres.AddDatabase("coord");
var coordTestDb = postgres.AddDatabase("coord-test", "coord_test");

// Discover the development endpoint with aspire describe api.
// Launch via mise so the pinned Go toolchain is used regardless of which
// shell started Aspire (a bare `go` can resolve to a different install and
// poison/clash with the shared build cache).
builder.AddExecutable("api", "mise", "..", "exec", "--", "go", "run", "./cmd/server")
    .WithHttpEndpoint(env: "PORT")
    .WithHttpHealthCheck("/healthz")
    // Inject OTEL_EXPORTER_OTLP_* (dashboard endpoint + x-otlp-api-key),
    // OTEL_SERVICE_NAME, and OTEL_RESOURCE_ATTRIBUTES so the server exports
    // telemetry to the Aspire dashboard (ADR 0014 D7). Dev-only: without
    // these variables the server's telemetry is a no-op.
    .WithOtlpExporter()
    .WithReference(coordDb)
    .WaitFor(coordDb);

builder.AddExecutable("integration-tests", "just", "..", "test-integration")
    .WithEnvironment("COORD_TEST_DATABASE_URL", coordTestDb.Resource.ConnectionStringExpression)
    .WaitFor(coordTestDb)
    .WithExplicitStart();

builder.Build().Run();
