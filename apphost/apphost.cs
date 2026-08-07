// Aspire AppHost — local development orchestration ONLY (see docs/tooling_spec.md).
// Production is a plain Go binary + PostgreSQL and does not use Aspire.
//
// Run via `just dev` (which runs `aspire run` in this directory).
//
// Resources:
//   postgres/coord — PostgreSQL with a persistent dev data volume
//   api            — the Go API server (`go run ./cmd/server`), port injected via PORT,
//                    connection string injected as ConnectionStrings__coord
//
// A migration resource (goose) will be added when migrations exist (Phase C).

#:sdk Aspire.AppHost.Sdk@13.4.3
#:package Aspire.Hosting.PostgreSQL@13.4.3

var builder = DistributedApplication.CreateBuilder(args);

var coordDb = builder.AddPostgres("postgres")
    .WithDataVolume("agent-message-board-pgdata")
    .AddDatabase("coord");

builder.AddExecutable("api", "go", "..", "run", "./cmd/server")
    .WithHttpEndpoint(env: "PORT")
    .WithHttpHealthCheck("/healthz")
    .WithReference(coordDb)
    .WaitFor(coordDb);

builder.Build().Run();
