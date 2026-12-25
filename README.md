# itestkit

`itestkit` runs integration tests from JSONC files. Wire your service and its dependencies in Go, then describe setup, calls, polling, expected results, and cleanup in fixtures. The core runner is independent of transports, databases, and brokers.

## Install

Requires Go 1.27 or newer.

```sh
go get github.com/n-r-w/itestkit/v2
# Install only the adapters you use:
go get github.com/n-r-w/itestkit/grpc/v2
go get github.com/n-r-w/itestkit/queue/kafka/v2
```

The root module contains the runner and lightweight presets. gRPC and Kafka are separate modules so their SDKs do not enter the root module graph. `docs/itestkit/examples` is a fourth, non-released module.

## Quick start

Register typed handlers under the names used in your fixtures. This example uses `embed.FS` and a harness with no shared suite resources:

```go
package integration_test

import (
    "context"
    "embed"
    "testing"

    "github.com/n-r-w/itestkit/v2"
)

//go:embed cases
var casesFS embed.FS

type harness struct{}

type caseFactory struct{}

func (caseFactory) NewCaseHarness(*testing.T, struct{}) harness { return harness{} }

type healthResponse struct {
    Status string `json:"status"`
}

func checkHealth(_ context.Context, _ harness, _ struct{}) (healthResponse, error) {
    // Replace this stub with a call to the system under test.
    return healthResponse{Status: "ready"}, nil
}

func TestIntegration(t *testing.T) {
    registry := itestkit.NewMapRegistry(map[string]itestkit.Handler[harness]{
        "CheckHealth": itestkit.JSONHandler(checkHealth),
    })
    cases, err := itestkit.LoadCases(casesFS, "cases", registry)
    if err != nil {
        t.Fatal(err)
    }
    itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), caseFactory{})
}
```

`cases/health.jsonc`:

```jsonc
{
  "name": "service is ready",
  "labels": ["smoke"],
  "steps": [
    {
      "id": "health",
      "kind": "action",
      "handler": "CheckHealth",
      "request": {},
      "expect": { "status": "ready" }
    }
  ]
}
```

## Core and fixture contracts

- `LoadCases` discovers and validates `.jsonc` files. Use `LoadCasesFromSources` for multiple roots; it preserves source order, sorts paths within each source, and rejects duplicate case names across sources. `Case[C]` carries the description, labels, and load-resolved `SuccessCode`; `WithCaseSkip` receives `CaseInfo` and runs before per-case harness creation, not before suite setup.
- `SuiteLifecycle` manages shared resources; `SuiteCaseHarnessFactory` creates each case harness. `WithStatusCodec` configures fixture status parsing at load time; `WithErrorInspector` classifies invocation errors at run time. Both default to `AlwaysOKStatus()`: success is `OK`, and no errors are recognized.
- Use `JSONHandler` for typed functions and `BindComponent` for typed methods on a component extracted from the harness. `MapRegistry` backs static handler maps; `ComposeRegistries` combines registries and rejects duplicate names. A handler can implement `StepKindValidator` to restrict the roles it accepts.
- The six step kinds are `prepare`, `action`, `publish`, `await`, `verify`, and `cleanup`. Non-cleanup execution stops on an unrecoverable failure; cleanup still runs. Use `expect` with optional `expect_mode` (`exact` by default, or `partial`) to compare a response, or `expect_error` with a non-success `code` and optional `message_contains` to consume an invocation error and keep running. Framework errors, mismatches, retry exhaustion, and cleanup failures cannot satisfy expected error codes.
- `await` can retry until a response or error matches. Give it a complete `retry` block (`timeout_ms`, `interval_ms`, optional `max_attempts`) or supply `WithDefaultAwaitRetry` at load time. An explicit block replaces the default rather than merging with it.
- A step expectation lets you omit the case-level `assert`. For a successful case with `assert.response`, the default target is the last output-producing `action`; use `assert.response_from_step` for another step. A consumed `expect_error` produces no output.
- Step templates work in requests, step expectations, and `assert.response`. For example, `"/orders/{{steps.create.response.id}}"` interpolates a scalar, while a string containing only one token preserves its JSON type. Step IDs cannot contain dots. To keep literal `{{steps.` text, write `\\{\\{steps.` in a JSONC string. Outputs are owned snapshots: `Handler.NormalizeResponse` followed by `NormalizeJSONValue`. Preserve any fields that later templates use.
- Public raw JSON uses `encoding/json/jsontext.Value`. The library uses `encoding/json/v2`; `DecodeStrictJSON` rejects unknown members and trailing data. `DecodeExpectedJSON` and `NormalizeJSONValue` preserve numeric tokens as `JSONNumber`, with lexical equality (`1` and `1.0` differ). Use `ValidateExpectedJSON` and `MatchExpectedJSON` for custom JSON comparisons.

See the [itestkit skill](docs/itestkit/SKILL.md) for precise fixture rules, the eleven supported matchers, and the example index.

## Case parallelism

`RunCases` is sequential by default. Use `WithParallelCases()` for up to 10 active cases per run or `WithParallelismLimit(n)` to enable parallel execution with a different limit. To cap several runs together, pass the same `NewParallelismLimiter(n)` to each via `WithParallelismLimiter`. A non-nil shared limiter overrides the local limit in either option order.

An explicit `go test -parallel N` lowers the selected limit to `min(limit, N)` in both fail-fast and continue-on-failure modes. Omitting the flag leaves the limit unchanged, regardless of Go's default. The flag alone does not enable parallel cases.

For example, run the [custom suite](docs/itestkit/examples/custom) in CI:

```sh
(cd docs/itestkit/examples && go test -race -p 2 -parallel 2 ./custom)
```

The suite configures 8 slots but admits at most 2 cases at once. Independent runs each get their own limit unless they share a limiter. Separately, `-p 2` limits concurrent Go commands such as package test binaries, not cases inside them.

## Presets and adapters

| Package (relative to its module) | Use it for |
| --- | --- |
| `httpkit` | Call an in-process handler or live HTTP server with one fixture format. Supports binary and multipart requests, auth hooks, opt-in media type and wire metadata, NDJSON, SSE, and event-driven HTTP waits. |
| `httpmock` | Plan, await, and verify outbound HTTP calls against default or named mocks. |
| `sqlcheck` | Execute SQL and assert query results using `database/sql`. |
| `queue/itest`, `queue/probe` | Publish inbound messages and plan or verify outbound broker messages without a broker SDK in the core. |
| `testcalendar` | Preprocess date and timestamp macros against a fixed test clock. |
| `github.com/n-r-w/itestkit/grpc/v2` | Register unary gRPC handlers, classify gRPC errors, normalize protobuf values, and run in-memory gRPC through `bufconn`. |
| `github.com/n-r-w/itestkit/queue/kafka/v2` | Provision per-case Kafka topics, publish consumer inputs, and verify producer outputs against a shared suite broker. |

See the [component guide](docs/itestkit/assets/components.md) for wiring and fixture fields, including [HTTP examples](docs/itestkit/examples/httpkit), [HTTP mock examples](docs/itestkit/examples/httpmock), and [SQL examples](docs/itestkit/examples/sqlcheck).

## Repository checks

From the repository root, run `task test` and `task lint` for the root, gRPC, and Kafka library modules, and `task deps:check` for root dependency isolation. Use `task fmt` to format Go code in the library modules.

```sh
# Fast tests in the isolated examples module:
(cd docs/itestkit/examples && go test -race ./...)

# Docker-dependent Kafka coverage (requires Docker):
(cd queue/kafka && go test -race -tags=integration ./...)
(cd docs/itestkit/examples && go test -race -tags=integration ./queue/inbound/... ./queue/outbound/...)
```

## Migrating from v1.6.0 to v2.0.0

1. Switch to Go 1.27+ and use the module paths in [Install](#install). Change `github.com/n-r-w/itestkit` to `github.com/n-r-w/itestkit/v2` and update root preset imports. Move `github.com/n-r-w/itestkit/grpc` and its `bufconn` package to the separate gRPC module; replace `queue/kafkaproducer` with `github.com/n-r-w/itestkit/queue/kafka/v2`.
2. Replace `Case[C, S]` with `Case[C]`. Convert status codecs and inspectors to string statuses; move the codec to `WithStatusCodec` on the loader and the inspector to `WithErrorInspector` on the runner. Use `SuiteCaseHarnessFactory` in place of `HarnessFactory`, and `NoopLifecycle()` when no suite resources are shared. Generated library mocks are now test-only.
3. Replace handler `json.RawMessage` parameters with `jsontext.Value`, adopt `encoding/json/v2` and `JSONNumber`, and check numeric and zero-value serialization. Core no longer auto-normalizes protobuf; use the gRPC adapter or its normalization helpers explicitly.
4. Check templates and assertions: rename step IDs containing dots, and preserve referenced fields in `NormalizeResponse` because templates now see normalized JSON rather than raw invocation values. Put response assertions on the steps that own them, use `expect_error` when later steps need to verify side effects, and move repeated retry policies into a loader default.
5. Replace `httpserver` with `httpkit`; choose the transport and handle the error returned by `httpkit.NewRegistry`. Keep `capture_media_type` and `wire` off to avoid adding those fields to existing exact fixtures. Plan every HTTP mock target you verify, even when you expect zero calls.

The MCP adapter (`mcp/v2`) and process helpers (`proc`) are deferred to v2.1; they are not part of v2.0.
