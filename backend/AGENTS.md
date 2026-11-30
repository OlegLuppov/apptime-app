# Backend Guidelines

## Structure

`cmd/server/main.go` is the Go entry point and is currently a stub. Place private application packages in `internal/`.

## Development and Testing

Run these commands from `backend/`:

- `go run ./cmd/server` runs the entry point.
- `go build ./...` builds all packages.
- `go test ./...` runs tests across all packages.

Place tests alongside their packages in `*_test.go` files. Format Go code with `gofmt` and follow standard Go naming conventions.
