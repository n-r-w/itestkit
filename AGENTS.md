# Project Rules

## Description

`itestkit` - a portable core for running integration tests on JSONC cases. The package is independent of any specific service, transport, or internal packages and operates through a set of interfaces.

See `README.md` for more details.

## Rules

1. Before finalizing, run `task test`, `task lint`, and `task deps:check` from the repository root. The first two check the library modules; `task deps:check` checks the root dependency graph.
2. The library modules are `.`, `grpc`, and `queue/kafka`. `docs/itestkit/examples` is an isolated, non-released module. Run its fast tests separately with `(cd docs/itestkit/examples && go test -race ./...)`. For Docker-dependent Kafka coverage, run `(cd queue/kafka && go test -race -tags=integration ./...)` and `(cd docs/itestkit/examples && go test -race -tags=integration ./queue/inbound/... ./queue/outbound/...)` with Docker available.
3. Run `task fmt` to fix Go formatting issues in library modules.
4. When code changes affect documented usage, update `docs/itestkit/SKILL.md`, its component guidance, and the affected examples in `docs/itestkit/examples`.