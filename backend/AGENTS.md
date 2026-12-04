# Backend Guidelines

## Structure

`cmd/server/main.go` is the Go entry point and is currently a stub. Place private application packages in `internal/`.

## Development and Testing

Run these commands from `backend/`:

- `go run ./cmd/server` runs the entry point.
- `go build ./...` builds all packages.
- `go test ./...` runs tests across all packages.

Place tests alongside their packages in `*_test.go` files. Format Go code with `gofmt` and follow standard Go naming conventions.

## API Documentation

Add Swaggo annotations to every new route and keep existing annotations in sync when a route's behavior, parameters, responses, or authentication changes. After adding or changing an API route, run `go generate ./cmd/server` and `npx --yes @redocly/cli@1.34.5 build-docs docs/swagger.yaml --output docs/redoc.html` from `backend/`. Include the regenerated `docs/swagger.json`, `docs/swagger.yaml`, and `docs/redoc.html` in the changes.
