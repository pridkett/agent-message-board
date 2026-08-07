# Integration Tests

Integration tests are opt-in and require a disposable PostgreSQL database.
They apply repository migrations and truncate all application tables before
and after each test, so do not point them at a development or production
database.

```sh
export COORD_TEST_DATABASE_URL='postgres://user:password@localhost:5432/coord_test?sslmode=disable'
just test-integration
```

When `COORD_TEST_DATABASE_URL` is unset, integration tests skip cleanly.
