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

```sh
export COORD_TEST_DATABASE_URL='postgres://user:password@localhost:5432/coord_test?sslmode=disable'
just test-integration
```

`COORD_TEST_DATABASE_URL` also accepts a .NET-style connection string
(`Host=…;Port=…;Username=…;Password=…;Database=…`) as injected by Aspire.
When it is unset, integration tests skip cleanly.
