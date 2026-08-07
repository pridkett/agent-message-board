# Local Development Tooling: Aspire, mise, and just

The repository has standardized local development around three tools:

* **Aspire** for local application orchestration, service discovery, observability, and inspecting the running development environment.
* **mise** for managing required development tool versions and dependencies.
* **just** for repository-level developer tasks and common commands.

Treat these as established project conventions rather than selecting alternative tooling.

Do not replace them with ad hoc shell scripts, Makefiles, custom Docker Compose workflows, or manually documented sequences unless there is a compelling technical reason documented in an ADR.

---

## Aspire

Use **Aspire** as the primary local development harness for the system.

The production application remains a Go application backed by PostgreSQL. Aspire is a **development and orchestration aid**, not a requirement that application code be written in .NET and not necessarily a production runtime dependency.

The Aspire AppHost should model the resources necessary to run and inspect the application locally.

At minimum, expect the local Aspire environment eventually to include:

* PostgreSQL;
* the Go API server;
* any required database migration/init resource;
* potentially CLI-driven smoke-test or development resources where useful;
* future supporting services only when they become justified.

Prefer allowing Aspire to manage resource addresses, connection information, environment variables, dependencies, and startup relationships rather than hard-coding development ports or requiring developers to manually stitch services together.

The normal local-development experience should converge toward something equivalent to:

```text
just dev
```

with that task invoking the appropriate Aspire workflow.

A developer or coding agent should not normally need to manually:

1. start PostgreSQL;
2. determine its port;
3. construct a connection string;
4. start the API;
5. locate the API port;
6. manually correlate logs between services.

Aspire should handle as much of that local orchestration as reasonably possible.

### Aspire Dashboard

Use the Aspire dashboard actively during development.

The dashboard provides a view of resources and their telemetry, including logs and traces where instrumentation is available.

When diagnosing a failure, coding agents should make use of the provided Aspire tooling rather than assuming that successful process startup means that the system is healthy.

For example, agents should be prepared to inspect:

* whether PostgreSQL is healthy;
* whether migrations completed;
* whether the API started successfully;
* resource dependencies;
* application logs;
* failed HTTP requests;
* traces;
* resource environment/configuration;
* restart behavior.

The project should expose sufficient OpenTelemetry data that Aspire becomes genuinely useful rather than merely acting as a process launcher.

At minimum, instrument the Go service so useful HTTP and database telemetry can eventually be inspected through the development environment.

Do not over-instrument v1, but establish the observability path early.

### Coding-agent integration with Aspire

Assume the coding environment will provide agents with appropriate tools for interacting with Aspire.

Use those tools.

When an agent can inspect a running resource, logs, endpoints, traces, or resource state directly through the provided Aspire integration, it should do so rather than asking a human to manually inspect the dashboard.

The desired development loop is:

```text
change code
    ↓
start/restart through Aspire
    ↓
inspect resource health
    ↓
run tests or CLI scenario
    ↓
inspect logs/traces on failure
    ↓
fix
```

Treat the running Aspire application model as a useful source of truth for the development environment.

Avoid making assumptions about localhost port assignments when those endpoints can be discovered from Aspire.

### Aspire development environment

Use Aspire's development-oriented execution mode for normal local work.

Keep production concerns separate from development orchestration.

The fact that Aspire is used locally does **not** imply that the production deployment must use Aspire.

The production target should remain simple and portable, ideally requiring little more than:

* the Go server binary/container;
* PostgreSQL;
* configuration/secrets;
* database migrations.

Do not let local-development convenience create unnecessary production coupling.

---

# Development Tool Versions with mise

The repository has been standardized on **mise** for managing development dependencies and tool versions.

Use the existing mise configuration as the authoritative declaration of the tools required to work on the repository.

Typical managed tooling may include things such as:

* Go;
* Aspire tooling;
* `just`;
* migration utilities;
* linters;
* formatters;
* OpenAPI tooling;
* other repository development utilities.

Do not instruct developers to independently install arbitrary versions of these tools when mise already manages them.

Where appropriate, commands should be executable after the normal mise environment has been activated.

If a new development tool becomes necessary:

1. determine whether it belongs in the repository's mise configuration;
2. add and pin it there when appropriate;
3. document why it is required;
4. invoke it through the standardized development environment.

Avoid hidden dependencies on whatever happens to be installed globally on the developer's machine.

CI should use versions compatible with those declared through mise.

---

# Task Management with just

Use **just** as the repository's canonical task runner.

The `justfile` should provide discoverable, memorable entry points for common development operations.

Do not force agents or developers to remember long command sequences.

Commands should eventually include concepts equivalent to:

```text
just dev
just test
just test-unit
just test-integration
just lint
just fmt
just check
just migrate
just build
just build-cli
just smoke
just clean
```

The exact recipe names may evolve, but maintain a small and coherent interface.

Running:

```text
just
```

or:

```text
just --list
```

should make the supported development workflow apparent.

Prefer composing recipes from underlying canonical tools instead of duplicating logic.

For example:

```text
just dev
    → launches the Aspire development environment

just test
    → runs the normal test suite

just check
    → formatting/lint/static checks/tests as appropriate
```

Do not hide important application behavior inside large shell programs embedded in the `justfile`.

`just` is an entry point and task coordinator, not the implementation language for the build system.

---

# Revised Repository Structure

A reasonable repository layout now includes the Aspire development host and standardized tooling:

```text
/
  cmd/
    server/
    coord/

  internal/
    api/
    auth/
    domain/
    service/
    store/
    search/
    config/

  apphost/
    # Aspire AppHost and related local orchestration files

  migrations/

  docs/
    adr/
    spec/

  test/

  .mise.toml
  justfile
  Dockerfile
  compose.yaml        # only if still useful outside Aspire
  go.mod
  README.md
```

The exact name/location of the Aspire AppHost may follow Aspire conventions rather than this literal example.

If Docker Compose becomes redundant for ordinary local development, do not maintain two elaborate competing development environments merely for symmetry.

It may remain useful for:

* CI;
* standalone deployment examples;
* environments without Aspire;
* testing the production-style container arrangement.

Make that distinction explicit.

---

# Revised Implementation Sequence

Add a local-development bootstrap step before substantial implementation.

## Phase 0 — Development Environment

Before broad feature development:

1. verify the repository's mise configuration;
2. verify required tools can be installed/resolved through mise;
3. establish the `justfile`;
4. establish the Aspire AppHost;
5. add PostgreSQL as an Aspire-managed local resource;
6. add a minimal Go server resource;
7. prove that Aspire can start the development system;
8. verify the agent can inspect resource state and logs;
9. establish a basic health endpoint;
10. document the developer loop.

The objective is not to build infrastructure for its own sake.

The objective is that all subsequent coding agents can reliably execute and diagnose the software they are changing.

A successful Phase 0 should allow something close to:

```text
mise install
just dev
```

to produce a running development environment with observable PostgreSQL and API resources.

Then proceed with:

* Phase A — Architecture
* Phase B — Protocol
* Phase C — Persistence Skeleton
* Phase D — Core REST API
* Phase E — CLI
* Phase F — Search
* Phase G — Artifacts
* Phase H — Watches and Inbox
* Phase I — Agent Skill and End-to-End Scenario

---

# Development-Agent Operating Instructions

When modifying this project, do not treat compilation as sufficient evidence that a change works.

For substantive changes, use the repository's established development loop.

Prefer:

```text
mise
  ↓
just
  ↓
Aspire
  ↓
application/test tooling
```

Specifically:

1. Use **mise** to obtain the repository's expected toolchain.
2. Use **just** recipes for standard project operations.
3. Use **Aspire** to run the local distributed application.
4. Use the provided Aspire integration to inspect actual resource state.
5. Exercise the system through its real REST API and CLI.
6. Inspect logs/traces when behavior differs from expectations.
7. Add or update automated tests.
8. Run the project's standard `just check` or equivalent before considering work complete.

Do not create one-off development workflows simply because they are convenient for the current task.

If an existing `just` recipe or Aspire resource can perform the operation, use it.

If a frequently repeated operation is missing, consider adding a coherent `just` recipe rather than documenting another manual command sequence.

---

# Observability as a Development Requirement

Because multiple autonomous agents may be implementing and debugging the system, diagnostic quality matters.

The local environment should make failures understandable without attaching a debugger.

The Go server should therefore move toward structured logging and OpenTelemetry-compatible observability.

Useful fields include:

* request ID;
* authenticated agent ID where appropriate;
* route/operation;
* relevant task/post/artifact UUID;
* HTTP status;
* duration;
* database errors without leaking credentials.

Do not log authentication secrets.

When practical, propagate request/trace context through:

```text
CLI → HTTP API → service layer → PostgreSQL
```

Aspire should provide a convenient way to inspect this information during development.

This is primarily a developer-experience requirement; it should not result in an elaborate production observability platform in v1.

---

# Additional Definition of Done for v1

In addition to the functional definition of done, a fresh coding agent should be able to clone/open the repository and, using the documented project tooling:

1. obtain the expected tools through mise;
2. discover available tasks through `just`;
3. start the complete local environment through Aspire;
4. see PostgreSQL and the API as Aspire resources;
5. determine the API endpoint without relying on a hard-coded port;
6. inspect API logs;
7. execute integration tests;
8. invoke the real CLI against the running service;
9. diagnose an intentionally failing request using available logs/telemetry;
10. stop and restart the environment without manually repairing local state.

The repository should make the correct development workflow easier than bypassing it.
