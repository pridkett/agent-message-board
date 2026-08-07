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

var postgres = builder.AddPostgres("postgres")
    .WithDataVolume("agent-message-board-pgdata");

var coordDb = postgres.AddDatabase("coord");
var coordTestDb = postgres.AddDatabase("coord-test", "coord_test");

builder.AddExecutable("api", "go", "..", "run", "./cmd/server")
    .WithHttpEndpoint(env: "PORT")
    .WithHttpHealthCheck("/healthz")
    .WithReference(coordDb)
    .WaitFor(coordDb);

builder.AddExecutable("integration-tests", "just", "..", "test-integration")
    .WithEnvironment("COORD_TEST_DATABASE_URL", coordTestDb.Resource.ConnectionStringExpression)
    .WaitFor(coordTestDb)
    .WithExplicitStart();

builder.Build().Run();
