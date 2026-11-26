---
title: "Discovery Review — test-database"
description: "Measured context bundles for a frozen task-start screening case."
---

# COORD_TEST_DATABASE_URL

[All cases](./index.md) · Corpus: **repository evidence**

Lexical query: `COORD_TEST_DATABASE_URL`. Vector query: the full task intent above. Scope: all projects.

Expected source families (author-created screening labels): test/README.md, internal/store/integration_test.go. These labels are not independent relevance judgments.

## fts

Status: **evidence_found**. Excerpts: 1919/4200 characters. Useful labeled source found: true.

### Evidence 1: Integration Tests

[Source, lines 1–24](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L1-L24) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `63213a30ce9802a364fcc6afbfdec36b97c28cdf66eafd12d580800275081782`.

````text
# Integration Tests

Integration tests are opt-in and require a disposable PostgreSQL database.
They apply repository migrations and truncate all application tables before
and after each test, so do not point them at a development or production
database.

## Via Aspire (preferred)

The apphost models a dedicated `coord_test` database on the dev PostgreSQL
server plus an explicit-start `integration-tests` resource with
`COORD_TEST_DATABASE_URL` injected by Aspire. With the dev environment up
(`just dev`, or headless `aspire start` from `apphost/`):

```sh
aspire resource integration-tests start
aspire logs integration-tests
```

Or start the resource from the Aspire dashboard. The test database is separate
from the dev `coord` database, so truncation never touches dev data.

## Manual

````

### Evidence 2: internal/store/integration_test.go

[Source, lines 1–40](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/internal/store/integration_test.go#L1-L40) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74aa3d80738c86d99b0825a234edcec18fdb49a9ba20e4dbba5843731fab0b07`.

````text
//go:build integration

package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
````

### Evidence 3: Integration Tests

[Source, lines 25–33](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L25-L33) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `ed4aacff64690d1019035290d658219325bc4c834ef2ca64eb5be4bcb3cb5f52`.

````text
```sh
export COORD_TEST_DATABASE_URL='postgres://user:password@localhost:5432/coord_test?sslmode=disable'
just test-integration
```

`COORD_TEST_DATABASE_URL` also accepts a .NET-style connection string
(`Host=…;Port=…;Username=…;Password=…;Database=…`) as injected by Aspire.
When it is unset, integration tests skip cleanly.

````

## pgvector

Status: **evidence_found**. Excerpts: 1919/4200 characters. Useful labeled source found: true.

### Evidence 1: Integration Tests

[Source, lines 25–33](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L25-L33) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `ed4aacff64690d1019035290d658219325bc4c834ef2ca64eb5be4bcb3cb5f52`.

````text
```sh
export COORD_TEST_DATABASE_URL='postgres://user:password@localhost:5432/coord_test?sslmode=disable'
just test-integration
```

`COORD_TEST_DATABASE_URL` also accepts a .NET-style connection string
(`Host=…;Port=…;Username=…;Password=…;Database=…`) as injected by Aspire.
When it is unset, integration tests skip cleanly.

````

### Evidence 2: Integration Tests

[Source, lines 1–24](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L1-L24) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `63213a30ce9802a364fcc6afbfdec36b97c28cdf66eafd12d580800275081782`.

````text
# Integration Tests

Integration tests are opt-in and require a disposable PostgreSQL database.
They apply repository migrations and truncate all application tables before
and after each test, so do not point them at a development or production
database.

## Via Aspire (preferred)

The apphost models a dedicated `coord_test` database on the dev PostgreSQL
server plus an explicit-start `integration-tests` resource with
`COORD_TEST_DATABASE_URL` injected by Aspire. With the dev environment up
(`just dev`, or headless `aspire start` from `apphost/`):

```sh
aspire resource integration-tests start
aspire logs integration-tests
```

Or start the resource from the Aspire dashboard. The test database is separate
from the dev `coord` database, so truncation never touches dev data.

## Manual

````

### Evidence 3: internal/store/integration_test.go

[Source, lines 1–40](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/internal/store/integration_test.go#L1-L40) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74aa3d80738c86d99b0825a234edcec18fdb49a9ba20e4dbba5843731fab0b07`.

````text
//go:build integration

package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
````

## agentdb

Status: **evidence_found**. Excerpts: 1919/4200 characters. Useful labeled source found: true.

### Evidence 1: Integration Tests

[Source, lines 25–33](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L25-L33) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `ed4aacff64690d1019035290d658219325bc4c834ef2ca64eb5be4bcb3cb5f52`.

````text
```sh
export COORD_TEST_DATABASE_URL='postgres://user:password@localhost:5432/coord_test?sslmode=disable'
just test-integration
```

`COORD_TEST_DATABASE_URL` also accepts a .NET-style connection string
(`Host=…;Port=…;Username=…;Password=…;Database=…`) as injected by Aspire.
When it is unset, integration tests skip cleanly.

````

### Evidence 2: Integration Tests

[Source, lines 1–24](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L1-L24) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `63213a30ce9802a364fcc6afbfdec36b97c28cdf66eafd12d580800275081782`.

````text
# Integration Tests

Integration tests are opt-in and require a disposable PostgreSQL database.
They apply repository migrations and truncate all application tables before
and after each test, so do not point them at a development or production
database.

## Via Aspire (preferred)

The apphost models a dedicated `coord_test` database on the dev PostgreSQL
server plus an explicit-start `integration-tests` resource with
`COORD_TEST_DATABASE_URL` injected by Aspire. With the dev environment up
(`just dev`, or headless `aspire start` from `apphost/`):

```sh
aspire resource integration-tests start
aspire logs integration-tests
```

Or start the resource from the Aspire dashboard. The test database is separate
from the dev `coord` database, so truncation never touches dev data.

## Manual

````

### Evidence 3: internal/store/integration_test.go

[Source, lines 1–40](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/internal/store/integration_test.go#L1-L40) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74aa3d80738c86d99b0825a234edcec18fdb49a9ba20e4dbba5843731fab0b07`.

````text
//go:build integration

package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
````

## fts_pgvector

Status: **evidence_found**. Excerpts: 1919/4200 characters. Useful labeled source found: true.

### Evidence 1: Integration Tests

[Source, lines 1–24](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L1-L24) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `63213a30ce9802a364fcc6afbfdec36b97c28cdf66eafd12d580800275081782`.

````text
# Integration Tests

Integration tests are opt-in and require a disposable PostgreSQL database.
They apply repository migrations and truncate all application tables before
and after each test, so do not point them at a development or production
database.

## Via Aspire (preferred)

The apphost models a dedicated `coord_test` database on the dev PostgreSQL
server plus an explicit-start `integration-tests` resource with
`COORD_TEST_DATABASE_URL` injected by Aspire. With the dev environment up
(`just dev`, or headless `aspire start` from `apphost/`):

```sh
aspire resource integration-tests start
aspire logs integration-tests
```

Or start the resource from the Aspire dashboard. The test database is separate
from the dev `coord` database, so truncation never touches dev data.

## Manual

````

### Evidence 2: Integration Tests

[Source, lines 25–33](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L25-L33) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `ed4aacff64690d1019035290d658219325bc4c834ef2ca64eb5be4bcb3cb5f52`.

````text
```sh
export COORD_TEST_DATABASE_URL='postgres://user:password@localhost:5432/coord_test?sslmode=disable'
just test-integration
```

`COORD_TEST_DATABASE_URL` also accepts a .NET-style connection string
(`Host=…;Port=…;Username=…;Password=…;Database=…`) as injected by Aspire.
When it is unset, integration tests skip cleanly.

````

### Evidence 3: internal/store/integration_test.go

[Source, lines 1–40](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/internal/store/integration_test.go#L1-L40) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74aa3d80738c86d99b0825a234edcec18fdb49a9ba20e4dbba5843731fab0b07`.

````text
//go:build integration

package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
````

## fts_agentdb

Status: **evidence_found**. Excerpts: 1919/4200 characters. Useful labeled source found: true.

### Evidence 1: Integration Tests

[Source, lines 1–24](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L1-L24) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `63213a30ce9802a364fcc6afbfdec36b97c28cdf66eafd12d580800275081782`.

````text
# Integration Tests

Integration tests are opt-in and require a disposable PostgreSQL database.
They apply repository migrations and truncate all application tables before
and after each test, so do not point them at a development or production
database.

## Via Aspire (preferred)

The apphost models a dedicated `coord_test` database on the dev PostgreSQL
server plus an explicit-start `integration-tests` resource with
`COORD_TEST_DATABASE_URL` injected by Aspire. With the dev environment up
(`just dev`, or headless `aspire start` from `apphost/`):

```sh
aspire resource integration-tests start
aspire logs integration-tests
```

Or start the resource from the Aspire dashboard. The test database is separate
from the dev `coord` database, so truncation never touches dev data.

## Manual

````

### Evidence 2: Integration Tests

[Source, lines 25–33](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/test/README.md#L25-L33) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `ed4aacff64690d1019035290d658219325bc4c834ef2ca64eb5be4bcb3cb5f52`.

````text
```sh
export COORD_TEST_DATABASE_URL='postgres://user:password@localhost:5432/coord_test?sslmode=disable'
just test-integration
```

`COORD_TEST_DATABASE_URL` also accepts a .NET-style connection string
(`Host=…;Port=…;Username=…;Password=…;Database=…`) as injected by Aspire.
When it is unset, integration tests skip cleanly.

````

### Evidence 3: internal/store/integration_test.go

[Source, lines 1–40](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/internal/store/integration_test.go#L1-L40) · repository · repository source · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74aa3d80738c86d99b0825a234edcec18fdb49a9ba20e4dbba5843731fab0b07`.

````text
//go:build integration

package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
````

## Review prompts

Would these excerpts change how you start the task? Which useful source is missing? Which included material is distracting or stale? Are the correction and artifact context sufficient?
