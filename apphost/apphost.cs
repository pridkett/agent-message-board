// Aspire AppHost — local development orchestration ONLY (see docs/tooling_spec.md).
// Production is a plain Go binary + PostgreSQL and does not use Aspire.
//
// Run via `just dev` (interactive) or `just start` / `just stop` (headless).
// Do NOT run `aspire start`/`aspire run` directly: the postgres credentials
// come from 1Password via `op run`, which only the just recipes inject.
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

#:sdk Aspire.AppHost.Sdk@13.4.6
#:package Aspire.Hosting.PostgreSQL@13.4.6

var builder = DistributedApplication.CreateBuilder(args);

// Stable credentials from the environment (injected from 1Password via
// `op run` — see the just start/dev recipes). These are required: the
// persistent data volume was initialized with them, so letting Aspire
// generate credentials produces a postgres that fails auth against the
// volume and leaves the api stuck Waiting.
var envUser = Environment.GetEnvironmentVariable("POSTGRES_USER");
var envPassword = Environment.GetEnvironmentVariable("POSTGRES_PASSWORD");
if (string.IsNullOrEmpty(envUser) || string.IsNullOrEmpty(envPassword))
{
    throw new InvalidOperationException(
        "POSTGRES_USER/POSTGRES_PASSWORD are not set. Start the stack via `just start` " +
        "or `just dev` (op run injects the credentials); a bare `aspire start`/`aspire run` " +
        "would generate credentials that do not match the agent-message-board-pgdata volume.");
}

var postgres = builder.AddPostgres("postgres",
        userName: builder.AddParameter("postgres-user", envUser),
        password: builder.AddParameter("postgres-password", envPassword, secret: true))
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
