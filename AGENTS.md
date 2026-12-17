# AGENTS.md

## Project Overview

Ares Contrib is a collection of middleware packages for the Ares web framework (`github.com/xushuhui/ares`). This repository extends Ares with commonly-needed middleware while keeping the core framework lightweight.

## Architecture

### Middleware Structure

Each middleware is in its own package under `middleware/`:
- `cors/` - Cross-Origin Resource Sharing
- `jwt/` - JWT authentication
- `requestid/` - Request ID generation and tracking (stdlib `crypto/rand` UUID v4; `Get(ctx)` / `GetWithKey(ctx, key)`)
- `ratelimiter/` - Rate limiting per IP/key (`golang.org/x/time/rate`, `net/netip`, `atomic.Int64`)
- `gzip/` - Response compression (per-instance `sync.Pool`, implements `Unwrap()`)
- `secure/` - Security headers

All middleware follow the standard Go HTTP middleware pattern: `func(http.Handler) http.Handler`.

### Middleware Design Pattern

Each middleware package follows this structure:
- `New()` function accepting functional options
- `Option` type: `type Option func(*options)`
- Private `options` struct holding configuration
- `With*()` functions returning `Option`

## Development Commands

```bash
# Run all tests
go test ./...

# Run tests for specific middleware
go test ./middleware/cors/
go test ./middleware/jwt/

# Build all packages
go build ./...

# Run example
cd examples/basic && go run main.go
```

## Dependencies

- `github.com/golang-jwt/jwt/v5` - JWT implementation
- `golang.org/x/time/rate` - Token bucket rate limiting
- `github.com/xushuhui/ares` - Core Ares framework
