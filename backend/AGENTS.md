# Backend Guidelines

## Structure

`cmd/server/main.go` is the Go entry point and is currently a stub. Place private application packages in `internal/`.

## Development and Testing

Run these commands from `backend/`:

- `go run ./cmd/server` runs the entry point.
- `go build ./...` builds all packages.
- `go test ./...` runs tests across all packages.

Place tests alongside their packages in `*_test.go` files. Format Go code with `gofmt` and follow standard Go naming conventions.

## Database Data via MCP

When development requires inspecting database data, use the available PostgreSQL MCP server. Verify the connected database with `SELECT current_database()`, and use `list_schemas`, `list_objects`, or `get_object_details` to discover its structure. Use `execute_sql` for read-only SQL queries that return only the data needed for the task; for example, `SELECT COUNT(*) FROM public.users` counts user records.

The connected database and its data may differ between environments, so verify them before drawing conclusions. Do not include credentials or unnecessary personal data in the output. If the PostgreSQL MCP server is unavailable, report that instead of assuming a connection or result.

## API Documentation

Add Swaggo annotations to every new route and keep existing annotations in sync when a route's behavior, parameters, responses, or authentication changes. After adding or changing an API route, run `go generate ./cmd/server` and `npx --yes @redocly/cli@1.34.5 build-docs docs/swagger.yaml --output docs/redoc.html` from `backend/`. Include the regenerated `docs/swagger.json`, `docs/swagger.yaml`, and `docs/redoc.html` in the changes.
