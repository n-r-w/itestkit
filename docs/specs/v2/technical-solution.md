# Technical Solution: itestkit v2

## Problem Statement

`github.com/n-r-w/itestkit` (`v1.6.0`) was designed around short request-response integration tests (typically one main action step followed by one case-level `assert.response`, in-process `net/http.Handler` calls, a single outbound HTTP mock, and transport-level error codes). Analysis across four distinct real-world test suites totaling 1,615+ JSONC cases and 20,870+ steps — a live daemon (`subfleet`: 206 cases / 7,194 steps), an HTTP+PostgreSQL payment service (`gamepult`: 856 cases / 8,853 steps), a gRPC+Kafka+MongoDB pricing engine (`new-calc-price`: 532 cases / 4,772 steps), and a gRPC orchestrator (`cp-gateway`: 21 cases / 51 steps) — exposes recurring structural gaps and dependency friction:

- **High JSONC assertion and plumbing overhead:** Custom `Verify` / `VerifyHTTP` / `VerifyDatabaseState` steps account for 2,174 steps (30.2%) in `subfleet` and 1,941 steps in `gamepult`. Because `assert.response` checks only one step and does not resolve `{{steps...}}` templates, 58%–73% of cases run additional steps after `assert.response_from_step`, and consumers maintain large runtime workarounds (896 LOC in `gamepult` alone) just to support dynamic expected values in final assertions.
- **Duplicate check handlers and verbose polling:** `kind: "await"` retries solely on Go `error != nil`, forcing twin handlers (`ReadSQLite`/`CheckSQLite`, `CallMCP`/`CheckMCP`, `CallHTTP`/`AwaitHTTP`, `VerifyDatabaseState`/`AwaitDatabaseState`) and dummy error codecs/responses (69/69 consumer cases in `new-calc-price`). Every `await` step repeats all three `retry` fields (`timeout_ms`, `interval_ms`, `max_attempts`), even though 71%–97% of `await` steps in a suite share identical retry tuples.
- **No step-level expected errors:** Expecting a transport/gRPC error via top-level `assert.code != Success()` aborts execution immediately after the failing `action`, preventing subsequent `verify` steps (`VerifyExternalCalls`, `VerifyHTTPCalls`, `VerifyOutbound`, database checks) from asserting side effects and mock call counts on error paths (`cp-gateway`).
- **Whole-string-only request templates:** `request_template.go` replaces only strings whose entire value is `{{steps.<id>.response...}}`. Consumers build ad-hoc side-channel path fields (313 HTTP steps in `subfleet`), `path_segments` arrays (510 steps in `gamepult`), and synthetic string-join handlers (42 `JoinText` steps in `gamepult`).
- **Go integration boilerplate and unnormalized step outputs:** Suites reimplement 4-method typed `Handler[C]` wrappers (up to 90 handlers per suite), always-OK `StatusCodec`/`ErrorInspector`, no-op `SuiteLifecycle`, registry composition, and `json.Marshal` -> `DecodeExpectedJSON` round-trips (because `stepOutputs` stores raw pre-normalized `Invoke` return values).
- **HTTP and outbound mock gaps:** `itestkit/httpserver` hardcodes `httpHandler.ServeHTTP(httptest.NewRecorder(), req)`. It cannot target a live loopback daemon, inspect observable HTTP transport metadata (`DisableCompression`, `Content-Length`, `Transfer-Encoding`), decode `application/x-ndjson`, maintain stateful SSE streams or event-driven HTTP waits, sign authenticated requests (`WithAuthScheme`, 984 steps in `gamepult`), or upload raw base64 binary bodies. Meanwhile, `httpmock.NewRegistry` supports only a single mock server, forcing multi-integration services (`gamepult`: 7 providers, 1,372 steps) to rewrite all three preset handlers.
- **Incomplete queue and SQL presets:** No stdlib `database/sql` preset exists for SQL inspection. `queue/kafkaproducer` and `queue/itest` cover outbound verification only, forcing Kafka consumer suites (`new-calc-price`) to duplicate container startup, topic creation, and single/batch publish handlers (~250 LOC).
- **Heavy transitive dependency graph and root package leaks:** `itestkit@v1.6.0/go.mod` carries 80+ indirect modules driven primarily by `queue/kafkaproducer` (`testcontainers-go`, `docker/docker`, `IBM/sarama`, `opentelemetry`) and `grpc`. Although Go module graph pruning keeps unimported subpackages out of a consumer's compiled binary and `go.mod`, all root `itestkit/go.mod` entries remain in the consumer's MVS graph (`go list -m all`), imposing version floors and surfacing unrelated CVEs in module-level scanners. Furthermore, the root package itself imports `google.golang.org/protobuf` (reflection-based proto normalization in `runner.go`) and ships non-test `*_mock.go` files that leak `go.uber.org/mock/gomock` into downstream builds.

## Proposed Solution

Release `github.com/n-r-w/itestkit/v2` on Go 1.27+ with `encoding/json/v2` and `encoding/json/jsontext` as a multi-module repository that keeps core and stdlib/lightweight presets in a lean root module, isolates heavy external-SDK adapters into dedicated nested Go modules, and moves documentation examples into a separate non-released examples module so root dependency isolation stays airtight. In `v2.0`, redesign core execution around a durable lossless JSON number model (`JSONNumber`), strict failure-provenance separation, `step.expect` + `step.expect_error`, retry-until-match `await`, inline `{{steps...}}` string interpolation, simplified `string` status handling, typed JSON handler helpers, expanded allowlist matchers, and label-based skipping; replace `httpserver` with a unified dual-transport `httpkit` package (in-process + live HTTP + auth signing + wire + NDJSON + SSE + event-driven wait); add multi-target dispatch to `httpmock`; add a zero-dependency `sqlcheck` preset over `database/sql`; extract `grpc/v2`; and extract bidirectional `queue/kafka/v2` (replacing `queue/kafkaproducer` and adding broker-agnostic inbound publish presets in `queue/itest`). Defer `mcp/v2` and narrowed `proc` helpers to a follow-up `v2.1` delivery on top of stabilized `v2.0` contracts.

### 1. Module Topology and Dependency Boundaries

Split modules strictly along heavy external-SDK boundaries plus a non-released examples module:

```mermaid
---
config:
  layout: elk
  flowchart:
    wrappingWidth: 700
    htmlLabels: true
---
flowchart TD
  subgraph examplesmod["Non-Released Module: docs/itestkit/examples/go.mod"]
    examples["`**docs/itestkit/examples**
    HTTP, gRPC, Kafka, calendar,
    and real service examples`"]
  end

  subgraph submodules["Nested Submodules (Heavy SDKs)"]
    grpc["`**grpc/v2**
    grpc, bufconn, protojsonview`"]
    kafka["`**queue/kafka/v2**
    inbound & outbound Kafka
    Sarama + testcontainers`"]
    mcp["`**mcp/v2 (v2.1)**
    modelcontextprotocol/go-sdk`"]
  end

  subgraph rootpresets["Root Module Presets: github.com/n-r-w/itestkit/v2"]
    presets["`**Stdlib & Lightweight Presets**
    httpkit, httpmock, sqlcheck,
    testcalendar, proc (v2.1)`"]
    qcore["`**queue/probe & queue/itest**
    inbound & outbound presets`"]
  end

  core["`**Root Core: github.com/n-r-w/itestkit/v2**
  runner, loader, JSONNumber,
  templates, matchers, JSONHandler`"]

  examples --> grpc
  examples --> kafka
  examples --> presets
  grpc --> core
  kafka --> qcore
  mcp -.-> core
  presets --> core
  qcore --> core
```

**Module boundary rules:**

- **Root module (`./go.mod` -> `module github.com/n-r-w/itestkit/v2`, `go 1.27`, tagged `v2.0.0`):**
  - Targets Go 1.27+ and uses `encoding/json/v2` + `encoding/json/jsontext` (`jsontext.Value`) across all library source files, with zero direct `encoding/json` v1 imports in library packages.
  - Updates all direct dependencies to current latest stable releases: `cenkalti/backoff/v7` (replacing `v5`), `google/go-cmp`, `pmezard/go-difflib`, `stretchr/testify`, `tailscale/hujson`, `golang.org/x/sync`.
  - Retains `testcalendar` in root `itestkit/v2` (used across 50%–93% of cases in business services; `tailscale/hujson` requires only `google/go-cmp`, which is already a root dependency, adding zero incremental transitive modules).
  - Removes `google.golang.org/protobuf` completely from the root module.
  - Moves all generated `*_mock.go` files (`interfaces_mock.go`, `httpkit/*_mock.go`, `queue/itest/interfaces_mock.go`) to `*_mock_test.go` so `go.uber.org/mock/gomock` never appears in non-test package dependency closures (keeping `tool go.uber.org/mock/mockgen` as a dev tool dependency).
  - Keeps `internal/jsonsubset` inside the root module (shared by `httpmock` and `queue/probe`).
- **gRPC submodule (`./grpc/go.mod` -> `module github.com/n-r-w/itestkit/grpc/v2`, `go 1.27`, tagged `grpc/v2.0.0`):**
  - Owns `grpc`, `grpc/bufconn`, and `grpc/internal/protojsonview` (relocated from root `internal/protojsonview` because Go's `internal` path rule rejects imports from `github.com/n-r-w/itestkit/grpc/v2` into `github.com/n-r-w/itestkit/v2/internal/...`).
  - Production imports depend only on `github.com/n-r-w/itestkit/v2` and current latest stable `google.golang.org/grpc` and `google.golang.org/protobuf` (test files also use `stretchr/testify`).
  - Uses `/v2` module path suffix to avoid `ambiguous import` collisions with `github.com/n-r-w/itestkit@v1.x` during gradual migrations.
- **Kafka submodule (`./queue/kafka/go.mod` -> `module github.com/n-r-w/itestkit/queue/kafka/v2`, `go 1.27`, tagged `queue/kafka/v2.0.0`):**
  - Replaces `queue/kafkaproducer` and covers both **inbound** (consumer publishing + topic provisioning) and **outbound** (producer verification) Kafka testing.
  - Production imports depend on `github.com/n-r-w/itestkit/v2` (`queue/itest` and `queue/probe`) and current latest stable `IBM/sarama` and `testcontainers-go/modules/kafka` (plus `tool go.uber.org/mock/mockgen` and `stretchr/testify` for local mock generation/tests).
  - Uses `/v2` suffix for collision-free migration.
- **Examples module (`./docs/itestkit/examples/go.mod`, non-released):**
  - Isolates all example packages (`grpc`, `extapigrpcadapter`, `extapigrpcsync`, `queue/outbound`, `real`, `httpkit`, `sqlcheck`, etc.) from root `go.mod` so running `go mod tidy` on root never pulls `grpc/v2`, `queue/kafka/v2`, or their external SDKs back into the root module graph and never creates a release bootstrap cycle.
- **Deferred `v2.1` additions (out of `v2.0` scope):**
  - `./mcp/go.mod` -> `module github.com/n-r-w/itestkit/mcp/v2` (`go 1.27`, latest `modelcontextprotocol/go-sdk`).
  - `./proc` package in root module `github.com/n-r-w/itestkit/v2/proc` (narrowed to genuinely reusable process-supervision/binary primitives validated across consumers; see Overengineering section).

### 2. Core Engine Redesign

#### 2.1 Simplified Status Model, Lifecycle, Options, and `ifaceguard` Policy

In `v1.6.0`, status type `S comparable` propagates across `Case[C, S]`, `Assert[S]`, `StatusCodec[S]`, `ErrorInspector[S]`, `LoadCases[C, S]`, and `RunCases[SC, C, S]`, even though the runner only compares `actualCode == expectedCode` and formats codes in diagnostics.

In `v2`:

- **String-based status contracts:**
  - `StatusCodec`: `Parse(raw string) (string, error)` and `Success() string`.
  - `ErrorInspector`: `FromError(err error) (code string, message string, ok bool)`.
  - `grpc/v2.StatusCodec.Parse` validates strictly against gRPC `codes.Code.String()` names and returns the canonical name; `grpc/v2.ErrorInspector.FromError` returns `statusErr.Code().String()`.
- **Single generic parameter on cases:** `Case[C any]` (removing `S comparable`), storing the resolved `SuccessCode string` captured during `LoadCases` so load and run cannot disagree on the success status.
- **Library-owned defaults and `ifaceguard.cfg` policy:**
  - Provide `AlwaysOKStatus()` (implementing `StatusCodec` + `ErrorInspector`, accepting `"OK"`, `Success() == "OK"`, `FromError` returning `("", "", false)`) as the default when no codec/inspector is supplied.
  - Provide `NoopLifecycle()` implementing `SuiteLifecycle[struct{}]` so suites with per-case-only harnesses avoid dummy `SetupSuite`/`TeardownSuite` methods.
  - Because `itestkit` is a reusable library providing convenient built-in implementations of its own extension ports (`HandlerRegistry`, `StatusCodec`, `ErrorInspector`, `SuiteLifecycle`), explicitly register those library-default interfaces in `ifaceguard.cfg` (`ignoreinterfaces`) and extend file exclusions to `.*_mock_test\.go$` rather than avoiding helper constructors. All transport/preset harness contracts (`httpkit`, `httpmock`, `sqlcheck`, `queue/itest`) remain strictly consumer-owned without exceptions.
- **Single-owner functional options (no conflicting load/run duplication):**
  - `LoadCases[C any](source CaseSource, rootDir string, registry HandlerRegistry[C], opts ...LoadCasesOption) ([]Case[C], error)`
  - `LoadCasesFromSources[C any](registry HandlerRegistry[C], sources []SourceRoot, opts ...LoadCasesOption) ([]Case[C], error)`
    - `type SourceRoot struct { Name string; Source CaseSource; RootDir string }`
    - Preserves caller-supplied source order, sorts paths deterministically within each source, requires the union of all sources to contain at least one case (empty individual sources are permitted unless rejected by caller), and includes `SourceRoot.Name` (or 0-based index if `Name == ""`) in duplicate-case-name errors.
  - `LoadCasesOption`:
    - `WithStatusCodec(StatusCodec)` — single owner of fixture status parsing and `Case.SuccessCode` resolution (defaults to `AlwaysOKStatus()`).
    - `WithDefaultAwaitRetry(AwaitRetry)` — single owner of default `await` retry policy; resolved at load time so missing `retry` blocks fail fast during `LoadCases`.
  - `RunCases[SC any, C any](t *testing.T, cases []Case[C], lifecycle SuiteLifecycle[SC], caseFactory SuiteCaseHarnessFactory[SC, C], opts ...RunCasesOption)`
  - `RunCasesOption`:
    - `WithErrorInspector(ErrorInspector)` — runtime error classifier (defaults to `AlwaysOKStatus()`).
    - `WithCaseSkip(func(CaseInfo) (skip bool, reason string))` — skips matching cases before case-harness creation.
    - Existing `WithContinueOnFailure()`, `WithParallelCases()`, `WithParallelismLimit(int)`, `WithParallelismLimiter(*ParallelismLimiter)`.
- Remove the unused exported `HarnessFactory[C]` interface from `interfaces.go` (keep the internal adapter unexported in `runner.go`).

#### 2.2 Durable Exact JSON Number Model, Lossless Projection, and `encoding/json/v2` Rules

Go 1.27 `encoding/json/v2` decodes numbers into `float64` when unmarshaling into `any`, and `jsontext.Decoder` returns borrowed slices/tokens whose backing storage is invalidated on subsequent reads. To prevent silent rounding of 64-bit integers (such as `9007199254740993` -> `9007199254740992`) and guarantee consistent comparisons across core, `MatchExpectedJSON`, templates, HTTP, SQL, queue, and gRPC:

- **Exported `JSONNumber` type:**
  - `type JSONNumber string` storing the exact owned JSON numeric token (copied immediately out of `jsontext.Decoder` via `string(tok.String())` — never retaining borrowed decoder buffers and never calling lossy `jsontext.Value.Canonicalize()`).
  - Implements `json.MarshalerTo` (writes the raw JSON number token, never a quoted string) and `json.UnmarshalerFrom` (validates numeric token syntax and stores an owned copy).
  - **Equality policy (`DEC.11`):** strict lexical equality (`JSONNumber("1") != JSONNumber("1.0")`), preserving `v1` `json.Number` comparison semantics.
- **Canonical lossless JSON tree:**
  - `DecodeExpectedJSON(raw jsontext.Value) (any, error)` parses arbitrary JSON via `jsontext.NewDecoder` into an owned tree consisting strictly of `nil`, `bool`, `string`, `JSONNumber`, `[]any`, and `map[string]any`.
  - `NormalizeJSONValue(value any) (any, error)` marshals any JSON-compatible Go value with `encoding/json/v2` (formatting Go `int`/`int64`/`uint64` losslessly; precision already discarded by a caller returning `float64` cannot be recovered) and decodes it through `DecodeExpectedJSON`.
  - `MatchExpectedJSON(expected, actual any, mode MatchMode) error` and the core runner share one canonical comparison path that converts both operands through `NormalizeJSONValue` (no-op fast path for values already in the canonical tree) before evaluating matchers and equality, ensuring Go `int`/`int64`/`float64` and `JSONNumber` behave consistently in both `exact` and `partial` modes.
- **`encoding/json/v2` serialization audit rules:**
  - Use `json.RejectUnknownMembers(true)` in `DecodeStrictJSON` (which also enforces single JSON value with no trailing data).
  - Audit all `itestkit` DTOs for `v2` tag differences: use `omitzero` instead of `omitempty` on numeric/bool fields where zero values must be omitted (e.g., `Cookie.MaxAge`, optional pointers), handle `nil` vs empty slices/maps explicitly, and emit deterministically sorted map keys for `ITESTKIT_RESPONSE_DUMP` and assertion diffs (`jsontext.Value` deterministic formatting without float canonicalization).
  - Document that `testcalendar` preprocesses via `hujson` (which standardizes trailing commas in wrapped sources) and keep JSONC comment-stripping behavior explicitly documented.

#### 2.3 Handler Ergonomics and Registry Composition

- **Typed JSON handler helpers (with inferred response type):**
  - `JSONHandler[C any, Req any, Resp any](fn func(context.Context, C, Req) (Resp, error)) Handler[C]`
  - `BindComponent[C any, Sub any, Req any, Resp any](extract func(C) Sub, fn func(Sub, context.Context, Req) (Resp, error)) Handler[C]`
  - Both accept ordinary typed Go functions/methods returning concrete `(Resp, error)` (no `(any, error)` wrapper closures needed), decode requests via `DecodeStrictJSON`, decode expected responses via `DecodeExpectedJSON`, and normalize responses via `NormalizeJSONValue`.
- **`jsontext.Value` contract:** Public raw JSON parameters and fields (`Handler.DecodeRequest`, `Handler.DecodeExpectedResponse`, `DecodeStrictJSON`, `DecodeExpectedJSON`, `httpkit.Request.Body`, etc.) use `encoding/json/jsontext.Value` natively.
- **`ComposeRegistries[C any](registries ...HandlerRegistry[C]) (HandlerRegistry[C], error)`:**
  - Preset constructors (`httpkit`, `httpmock`, `sqlcheck`, `queue/itest`, `grpc/v2`) reject duplicate names when optional custom handlers are passed directly, rather than silently overwriting via `maps.Copy`.
  - `ComposeRegistries` checks all `Supported()` names across input registries, fails fast on any duplicate name, returns sorted `Supported()`, and delegates `Resolve` cleanly (preserving dynamic resolution for custom registries if needed).
- **Proto normalization removal from core:** Delete `containsProtoMessage` / `normalizeProtoMessageValue` reflection paths from `runner.go`. `grpc/v2` owns protobuf normalization inside `HandlerSpec.NormalizeResponse` and exports `grpc.NormalizeValue`.

#### 2.4 JSONC Case Schema, Presence Tracking, Failure Provenance, and Execution Semantics

Extend `dto.go` using explicit presence tracking (pointers / raw `jsontext.Value` presence checks rather than `nil`-ambiguous `any` checks) so omitted `assert` vs `"assert": {}` vs `"assert": null`, omitted `expect` vs `"expect": null`, omitted `assert.response` vs `"response": null`, and omitted `max_attempts` vs `"max_attempts": 0` are strictly distinct.

```jsonc
{
  "name": "create task and verify error path side effects",
  "description": "Optional human description",
  "labels": ["live_daemon"],
  "steps": [
    {
      "id": "create",
      "kind": "action",
      "handler": "CallHTTP",
      "request": {
        "method": "POST",
        "path": "/api/v1/tasks",
        "body": { "name": "demo" }
      },
      "expect_mode": "partial",
      "expect": { "status": 202, "body": { "task_id": { "$not_empty": true } } }
    },
    {
      "id": "poll",
      "kind": "await",
      "handler": "QuerySQL",
      "request": {
        "sql": "SELECT status FROM tasks WHERE id = ?",
        "args": ["{{steps.create.response.body.task_id}}"]
      },
      "retry": { "timeout_ms": 3000, "interval_ms": 20 },
      "expect": { "rows": [{ "status": "ready" }] }
    },
    {
      "id": "bad-rpc",
      "kind": "action",
      "handler": "CheckOffer",
      "request": { "offer_id": "missing" },
      "expect_error": { "code": "Unavailable", "message_contains": "search failed" }
    },
    {
      "id": "verify-mocks",
      "kind": "verify",
      "handler": "VerifyHTTPCalls",
      "request": { "target": "search" }
    }
  ]
}
```

**Contract rules:**

1. **Strict failure-provenance separation (preventing false-positive tests):**
   - The runner tracks five distinct internal failure categories: (a) raw `Handler.Invoke` error, (b) step expectation failure (`expect` / `expect_error` mismatch), (c) framework/input error (template resolution, dynamic request decoding, response normalization, invalid matcher), (d) retry exhaustion, and (e) `cleanup` error.
   - **Only unconsumed raw `Handler.Invoke` errors** are ever passed to `ErrorInspector.FromError` for `step.expect_error` or top-level `assert.code != SuccessCode`.
   - Step expectation failures, framework/input errors, retry exhaustion, and `cleanup` errors are **independently fatal** and can never satisfy `step.expect_error` or top-level `assert.code`, nor be hidden behind `errors.Join`.
   - A raw `Handler.Invoke` error consumed by a matching `step.expect_error` does not propagate to top-level `assert.code`.
2. **Step-level response expectations (`expect`, `expect_mode`) and shared 6-cell evaluation matrix:**
   - `expect` is optional on `prepare`, `action`, `publish`, `await`, and `verify`; disallowed on `cleanup`. `"expect": null` explicitly expects JSON `null`.
   - `expect_mode` is optional (`"exact"` default, or `"partial"`) and rejected when `expect` is absent.
   - `step.expect` and `assert.response` share one evaluation pipeline without mutating loaded expectation trees:

   | Expectation Kind | Load Time | Execution Time |
   |---|---|---|
   | Static `exact`, no matchers | Decode via `Handler.DecodeExpectedResponse` | Normalize expected (and project to JSON if needed) and compare |
   | Static `exact` with matchers | Validate & preserve raw expectation tree | Materialize matchers against JSON actual -> `DecodeExpectedResponse` -> `NormalizeResponse` -> compare |
   | Templated `exact`, no matchers | Preserve raw tree | Resolve templates -> `DecodeExpectedResponse` -> `NormalizeResponse` -> compare |
   | Templated `exact` with matchers | Preserve raw tree | Resolve templates (fixture-authored matchers only) -> materialize -> `DecodeExpectedResponse` -> `NormalizeResponse` -> compare |
   | Static `partial` | Decode via `DecodeExpectedJSON` | Compare against canonical JSON projection of actual |
   | Templated `partial` | Preserve raw tree | Resolve templates -> compare against canonical JSON projection of actual |

   - **Non-round-trippable handler projections:** For handlers whose `NormalizeResponse` returns a derived JSON view that cannot round-trip through a strict protocol `DecodeExpectedResponse` (such as extra derived sibling fields on a gRPC response), the handler uses `DecodeExpectedJSON` as its `DecodeExpectedResponse` (the default for `JSONHandler`) so exact-mode comparison operates directly on the canonical JSON projection.
3. **Step-level error expectations (`expect_error`):**
   - Optional on `prepare`, `action`, `publish`, `await`, and `verify`; disallowed on `cleanup`; mutually exclusive with `expect` and `expect_mode`.
   - Shape: `{ "code": string, "message_contains"?: string }`, where `code` is validated at load time by `StatusCodec.Parse` and must not equal `SuccessCode`.
   - On match, the step succeeds without storing an entry in `stepOutputs`, and execution continues normally into subsequent `verify` or recovery steps.
4. **`await` retry semantics:**
   - `retry` may be omitted when `WithDefaultAwaitRetry` was passed to `LoadCases`; if neither step nor loader supplies a policy, `LoadCases` fails. When a step declares `retry`, it supplies a complete policy (`timeout_ms > 0`, `interval_ms > 0`, optional `max_attempts`). Explicit `max_attempts <= 0` is a load error; omitted `max_attempts` means bounded by `timeout_ms` only.
   - In `backoff/v7`, disable the default 15-minute `MaxElapsedTime` cap (`backoff.WithMaxElapsedTime(0)`) so the step's context deadline and `MaxAttempts > 0` are authoritative.
   - When neither `expect` nor `expect_error` is set, preserve `v1`'s post-deadline final probe so zero-count observation windows (such as Kafka zero-message verification) continue to work.
   - When `expect` is set: retry on invocation error or expectation mismatch (retaining last normalized response and diff across subsequent invocation errors); do **not** retry invalid templates, decode errors, normalization errors, or invalid matcher definitions.
   - When `expect_error` is set: retry on nil error or mismatched invocation error; **never** run or accept a post-deadline expired-context invocation error to satisfy `expect_error` (preventing runner timeouts from falsely satisfying `DeadlineExceeded`).
5. **Top-level `assert` and `ITESTKIT_RESPONSE_DUMP`:**
   - `"assert"` may be omitted when at least one step defines `expect` or `expect_error` (treated as `code = SuccessCode`, no top-level response check). Explicit `"assert": null` or `"assert": {}` is rejected at load time.
   - When `assert.code == SuccessCode` and `assert.response` is omitted, `LoadCases` succeeds iff at least one step defines `expect` or `expect_error` (and `response_mode` / `response_from_step` / `message_contains` are rejected when `response` is omitted).
   - When `assert.response` is present, it uses the same runtime template resolution and 6-cell matrix as `step.expect`.
   - Target selection (shared by `assert.response` and `ITESTKIT_RESPONSE_DUMP`): explicit `response_from_step` pointing to an `expect_error` step is rejected at load time; implicit target is the last successful output-producing `action` step (for `ITESTKIT_RESPONSE_DUMP`, falling back to the last output-producing non-cleanup step if no `action` produced output, or returning a clear error if no step produced output).

#### 2.5 Authoritative `stepOutputs` Projection and Inline Template Grammar

- **Two-stage output snapshot:** On each successful step invocation (without `expect_error`), the runner executes `Handler.NormalizeResponse(raw)` once and converts the result through `NormalizeJSONValue` into an owned, immutable-by-contract canonical JSON tree stored in `stepOutputs[step.ID]`. Templates (`{{steps.<id>.response...}}`), `step.expect`, `assert.response`, and `ITESTKIT_RESPONSE_DUMP` therefore observe the exact same JSON fields and `JSONNumber` values, even when a handler's `NormalizeResponse` returns a typed struct or embedded `jsontext.Value`.
  - **Non-destructive normalization contract (`DEC.05`):** `Handler.NormalizeResponse` must not destructively overwrite or change the type of a field consumed by downstream `{{steps...}}` templates (attach a derived sibling field instead).
- **Single-pass inline template grammar (`request_template.go`):**
  - Step IDs containing `.` are rejected at load time so `{{steps.<step-id>.response[.<path>]}}` is unambiguous.
  - Template detection and resolution share one single-pass scanner operating on **decoded JSON strings** (handling JSON escapes such as `\u007b\u007b` consistently).
  - If a trimmed string consists of exactly one token `"{{steps.<id>.response[.<path>]}}"`, replacement preserves the native JSON type (`object`, `array`, `JSONNumber`, `bool`, `null`, `string`).
  - If a string contains one or more `{{steps...}}` tokens mixed with literal text or adjacent tokens (`"{{steps.a.response.x}}{{steps.b.response.y}}"`), each token is resolved in a single pass (never recursively evaluating inserted data!) and formatted as a string; only JSON scalars (`string`, `JSONNumber`, `bool`) are permitted in embedded interpolation (objects, arrays, and `null` fail explicitly).
  - Unclosed or nested `{{steps...` tokens fail explicitly; braces without the `steps.` prefix (such as `"{{literal}}"` or `"{{rules.txt}}"`) remain untouched. Literal `{{steps.` data can be escaped as `\{\{steps.` (unescaped to `{{steps.` during scanning).
  - **Fixture-authored matcher safety:** In `step.expect` and `assert.response`, matcher object positions are identified from the fixture-authored JSON tree **before** whole-value template substitution, so an observed SUT object shaped like `{"$present": true}` substituted via `{{steps.x.response}}` is compared as literal JSON data rather than executed as matcher syntax. Template expressions inside matcher arguments (`{"$matches": "^prefix-{{steps.a.response.id}}$"}`, `{"$same_instant": "{{steps.a.response.ts}}"}`) are resolved before matcher validation/regex compilation (interpolation is literal text without automatic regex escaping).

#### 2.6 Expanded Semantic Matchers

Retain all six `v1` matchers (`$present`, `$absent`, `$same_instant`, `$rfc3339`, `$matches`, `$not_empty`) and add five strictly evidence-backed matchers usable in both `exact` and `partial` modes (and in `MatchExpectedJSON`):

| Matcher | Argument Shape | Behavior |
|---|---|---|
| `$contains` | `string` | Actual must be a `string` containing the exact literal substring (no regex escaping). |
| `$not_contains` | `string` or non-empty `[]string` | Actual must be a `string` not containing any listed literal substring (consistent with `$contains` and `$matches`). |
| `$unordered` | `[]any` | Actual must be an array of identical length with a 1-to-1 bijection matching every expected element (evaluated recursively with active match mode and nested matchers via polynomial bipartite matching and deterministic diagnostics; duplicate expected elements require distinct actual elements). |
| `$contains_items` | `[]any` | Actual must be an array containing distinct elements matching every expected item in any order; extra actual elements are allowed. |
| `$json` | any JSON value/matcher | Actual must be a `string` containing a single valid JSON value (no trailing data); decoded via `DecodeExpectedJSON` and compared recursively against the argument using the active match mode. |

**Matcher invariants:**
- **Strict allowlist:** Matcher recognition matches **only** the explicit allowlist of the eleven known single-key matcher objects above. Unknown `$`-prefixed JSON objects (such as MongoDB Extended JSON `{"$date": "..."}` or `{"$oid": "..."}`) are treated as ordinary literal JSON objects.
- **Invalid matcher vs non-match:** Invalid matcher arguments (such as malformed regexes inside `$unordered` candidates or `$absent` in `exact` mode) fail immediately as expectation errors rather than being swallowed as non-matching array edges.

#### 2.7 Case Metadata and Conditional Skipping

- Preserve `Description string` and `Labels []string` from `caseFile` onto `Case[C]`.
- Expose non-generic `CaseInfo` (`Name`, `SourcePath`, `Description`, `Labels`) and `WithCaseSkip(func(CaseInfo) (skip bool, reason string))` on `RunCasesOption`.
- When the predicate returns `skip == true`, the case subtest calls `t.Skip(reason)` before creating its case harness or running `prepare` steps (note: `SuiteLifecycle.SetupSuite` still runs per `RunCases` call unless caller filters `[]Case[C]` before `RunCases`).
- `Case[C].Labels` is also directly inspectable by callers partitioning loaded cases across startup-profile subtests with a shared `ParallelismLimiter`.

### 3. Unified HTTP and SSE Package and Multi-Target HTTP Mock

#### 3.1 `httpkit` Transport Selection and Harness Capabilities (`github.com/n-r-w/itestkit/v2/httpkit`)

`httpkit` replaces `httpserver` (named `httpkit` rather than `http` to avoid colliding with stdlib `net/http` imports). Because Go does not support interface unions on generic constraints, `httpkit.NewRegistry[C any](opts...)` and `httpkit.NewCallHandler[C any](opts...)` accept an unconstrained harness type `C any` and resolve consumer-owned capability interfaces cleanly:

- **Transport provider (implement one, or disambiguate with option):**
  - In-process: `HTTPHandler() http.Handler` (executes via `httptest.NewRecorder()`).
  - Live server: `HTTPBaseURL() string` (resolved per step so daemons started in a `Start` step work seamlessly; returns an explicit error if empty or invalid URL), with optional `HTTPClient() *http.Client` (never mutated by `httpkit`; default client does not follow redirects and has no cookie jar so fixture state stays authoritative).
  - If a harness implements both, `WithInProcessTransport()` or `WithLiveTransport()` is required; otherwise invocation fails clearly with an ambiguity error. If a harness implements neither, invocation fails clearly.
- **Optional state providers:**
  - `HTTPCookieJar() *httpkit.CookieJar` — per-case cookie storage. When `use_cookies: true`, `httpkit` attaches cookies from `CookieJar` and stores `Set-Cookie` responses (rejecting a caller-supplied `*http.Client` that also sets `Client.Jar != nil` to prevent duplicate cookie attachment).
  - `HTTPSSEStreams() *httpkit.SSEStreams` — per-case named SSE stream registry created via `httpkit.NewSSEStreams(t)` (binding the case-lifetime `t.Context()` and automatically registering `t.Cleanup` to close all streams).

#### 3.2 `CallHTTP` Request Pipeline and Response Contract

Preset handler name remains `CallHTTP`. Both transports execute the same deterministic 8-step request-construction pipeline:

1. **Validate** mutually exclusive body fields (`body`, `raw_body`, `raw_body_base64`, `multipart`), mutually exclusive query fields (`query`, `raw_query`), and transport capability (`wire` requires live transport).
2. **Build URL** preserving consistent decoded `URL.Path` and escaped `URL.RawPath`: substitute `path_params` (`map[string]string`) segment-by-segment with `url.PathEscape` without double-escaping `%2F` into `%252F`, fail on unresolved `{placeholders}` or unused `path_params`, encode `query` (`QueryValues`, accepting scalar `string` or `[]string`) or assign `raw_query` directly.
3. **Construct final body bytes** (`[]byte` slice, replayable for signing and retries): raw JSON bytes (`body`), string (`raw_body`), decoded base64 (`raw_body_base64`), or `multipart` (`fields` + `files[]` with `text`, `base64`, or registered `WithMultipartGenerator(name, FileGenerator)` where `type FileGenerator func(ctx context.Context, args jsontext.Value) (content []byte, contentType string, err error)`).
4. **Merge headers & host:** apply `WithDefaultHeaders(http.Header)` case-insensitively, overlay explicit `headers`, set generated `Content-Type` (e.g., multipart boundary) without discarding other headers, and set `req.Host` from `host` (failing if both `host` and an explicit `Host` header are supplied).
5. **Apply cookies & CSRF:** attach `CookieJar` cookies if `use_cookies: true`; copy `csrf.cookie` into `csrf.header` (failing if missing or already set manually).
6. **Sign final request (if `auth` is non-empty):** look up `WithAuthScheme(name, RequestSigner)` where `type RequestSigner[C any] func(ctx context.Context, harness C, req *http.Request, body []byte) error`. Passing `harness C` enables per-case credentials obtained from earlier steps, and passing replayable `body []byte` guarantees signing inspects final transmitted bytes (including multipart boundary) without exhausting `req.Body`.
7. **Execute** via `httptest.NewRecorder()` (in-process) or `*http.Client` (live, bounded by per-step `timeout_ms` or `WithRequestTimeout`).
8. **Capture and normalize response** according to the explicit representation stages below.

**Response representation and `wire` stages:**
- Capture transport-exposed encoded entity bytes and response headers (`resp.Body` always closed via deferred join even on normalization failure).
- If `wire` is enabled (`wire: { "disable_compression"?: bool }` — requires live transport and cloneable `*http.Transport` or default transport):
  - Evaluate `content_length_matches` against encoded entity length **only** when `resp.ContentLength >= 0` and method is not `HEAD` (omitted when unknown `-1` / chunked or `HEAD`).
  - Record observable `net/http` metadata (`content_encoding`, `transfer_encoding`).
  - If `Content-Encoding` is `gzip`, decompress to obtain decoded entity bytes (failing on malformed gzip); otherwise decoded bytes equal received bytes. Compute `decoded_sha256` on decoded bytes.
- Normalize application `body`:
  - If `WithBodyNormalizer(BodyNormalizer)` is configured, pass decoded bytes + `ResponseMeta` + `Request` to `NormalizeHTTPBody`; if `handled == true`, use its return value while retaining any requested `wire` fields.
  - Otherwise: `application/json` (and `+json`) decodes via `DecodeExpectedJSON` (preserving `JSONNumber`); `application/x-ndjson` splits strictly by line (`\n`, rejecting multiple JSON values on one line, tolerating optional trailing newline, including 1-based record index in errors) and decodes each line via `DecodeExpectedJSON` into `[]any`; other media types decode as trimmed UTF-8 string (or raw string in `wire` mode, failing cleanly on invalid UTF-8 unless handled by `BodyNormalizer`).
- **Response JSON shape (`omitzero` / presence-preserving):**
  - Always present: `status` (`int`).
  - Optional: `headers` (present iff `capture_headers` requested, with absent requested headers normalized as `[]`), `cookies` (present iff `capture_cookies` requested), `media_type` (present iff `capture_media_type: true` or `WithCaptureMediaType()` is enabled — preserving `v1` `httpserver.Response` exact-match shape by default), `body` (present when response body is non-empty, including explicit JSON `null`), and `wire` metadata fields (`content_encoding`, `transfer_encoding`, `content_length_matches`, `decoded_sha256`) strictly present **only** when `wire` mode is requested.

#### 3.3 Stateful SSE and Event-Driven Wait (`OpenSSE`, `ReadSSE`, `CloseSSE`, `WaitForHTTPState`)

All four preset handlers require live transport (`HTTPBaseURL()`) and `HTTPSSEStreams() *SSEStreams`.

- **Stream lifetime ownership:** `SSEStreams` owns a case-lifetime base context (`t.Context()` from `NewSSEStreams(t)`), completely decoupled from individual step or `await` contexts. Live SSE requests clone the HTTP client with `Timeout = 0` so client-wide timeouts never kill healthy streams between steps. Per-operation handshake and read deadlines use a mutex-synchronized guard around `context.AfterFunc` (stopping the guard under lock before checking whether expiration fired, and isolating stream handles by generation/instance so a late cancellation callback can never close a reopened stream of the same name).
- **`OpenSSE`:** `{ "name": string, "request": Request, "timeout_ms"?: int }` — fails if `name` is already open (reopening after explicit `CloseSSE` or EOF is allowed); defaults `Accept: text/event-stream` if unset; validates `200 OK` and `text/event-stream`. Disallowed inside `kind: "await"`.
- **`ReadSSE`:** `{ "name": string, "count": int, "event"?: string, "match"?: jsontext.Value, "allow_eof"?: bool, "allow_truncation"?: bool, "timeout_ms"?: int }` — ignores `:` keepalive comments, supports standard multi-line `data:`, decodes `data:` via `DecodeExpectedJSON` when `data_format` is `"json"` (default: JSON decode, falling back to plain string only when `"text"` mode is requested or explicitly configured so plain `"123"`/`"true"` vs malformed JSON are unambiguous), filters by `event` and partial `match`, distinguishes clean EOF after complete frames (`allow_eof`) from incomplete mid-frame EOF (`allow_truncation`), and treats cancellation/timeout as distinct failures.
- **`CloseSSE`:** `{ "name": string }` — idempotent cancel and close of the named stream.
- **`WaitForHTTPState`:** `{ "stream": string, "event"?: string, "event_match"?: jsontext.Value, "request": Request, "expect": jsontext.Value, "expect_mode"?: "partial"|"exact", "timeout_ms"?: int }`
  - Runs under one overall deadline covering both HTTP calls and SSE reads; disallowed inside outer `kind: "await"` (avoiding nested retry budgets).
  - Fails immediately on invalid request/expectation, missing/closed stream, or permanent configuration errors.
  - On valid HTTP response mismatch (via core `MatchExpectedJSON`, default `"partial"`), waits for 1 matching SSE event on `stream` and retries; on timeout, returns `errors.Join(timeoutErr, lastMismatchErr)` preserving the last meaningful JSON diff. Returns the matched normalized `CallHTTP` response on success.

#### 3.4 Multi-Target `httpmock` Dispatch (`github.com/n-r-w/itestkit/v2/httpmock`)

Retain all `v1.6.0` `httpmock` capabilities (`NewServer`, `NewPassThroughServer`, `NewHandler`, `NewPassThroughHandler`, zero-call plans, `strict`/`any` ordering, `body`/`body_subset`/`raw_body`/`form_body`/`form_body_subset`, `headers_present`, `count_mode`) and add optional named-server dispatch:

- `httpmock.NewRegistry[C any]()` accepts unconstrained `C any` and resolves:
  - `HTTPMock() *httpmock.Server` when `"target"` is empty;
  - `HTTPMockByName(name string) (*httpmock.Server, error)` when `"target"` is non-empty (so named-only harnesses do not need to implement an unused `HTTPMock()` method).
- Dedicated request envelopes for `PlanHTTPCalls`, `AwaitHTTPCalls`, and `VerifyHTTPCalls` carry optional `"target": string` (keeping `target` out of `httpmock.Plan`).
- `httpmock.Server` distinguishes an explicitly planned zero-call expectation (`planned == true, len(calls) == 0`) from an unplanned server (`planned == false` -> `Verify` / `Await` fails explicitly with an unplanned-server error so planning target A and verifying target B can never silently pass).

### 4. SQL Inspection Package

Zero external dependencies (`github.com/n-r-w/itestkit/v2/sqlcheck`, stdlib `database/sql` only; compatible with SQLite, PostgreSQL via `pgx/v5/stdlib`, MySQL, etc.). Operations are independent, context-bound, autocommit SQL calls (no cross-step transaction affinity over `*sql.DB` pools).

- **Consumer-owned interface & concrete helper:**
  ```go
  type dbProvider interface {
      AcquireSQLDB(ctx context.Context) (db *sql.DB, release func() error, err error)
  }
  ```
  - Export concrete embeddable `type StaticDB struct { DB *sql.DB }` implementing `AcquireSQLDB` (returning `s.DB, nil, nil`) so pooled harnesses can embed or delegate cleanly; per-step SQLite harnesses implement `AcquireSQLDB` directly with a `db.Close` release function.
  - Strict execution and cleanup order on every attempt: acquire -> execute with `ctx` -> read columns -> scan -> check `rows.Err()` -> close `rows` -> invoke `release` (preserving errors from all stages via `errors.Join` after ordered closure).
- **JSON-to-SQL positional argument conversion (`args`):**
  - `null` -> `nil`; `bool` -> `bool`; `string` -> `string`; `JSONNumber` -> `int64` when exact representable integer (preventing `float64` precision loss on 64-bit IDs), else `float64` for decimal/exponent values (explicit error on out-of-range integers); composite objects/arrays rejected explicitly.
- **Preset handlers (`sqlcheck.NewRegistry[C any]()`):**
  - **`ExecSQL`:** `{ "sql": string, "args"?: []any }` -> returns `{ "rows_affected"?: int64 }` (`rows_affected` is `*int64` with `omitzero`/`omitempty`, omitted when the driver reports `RowsAffected()` unsupported after successful DDL/command execution rather than fabricating `0`).
  - **`QuerySQL`:** `{ "sql": string, "args"?: []any, "format"?: "rows" | "column" }`
    - `"rows"` (default): rejects duplicate column names (advising SQL aliases), returns `{"rows": []map[string]any}` (empty result always `[]`, never `null`).
    - `"column"`: requires single-column result, returns `{"values": []any}`.
    - Deterministic driver-value normalization: SQL `NULL` -> JSON `null`; `time.Time` -> `time.RFC3339Nano` (preserving fractional seconds); valid UTF-8 `[]byte` -> `string` (invalid UTF-8 fails explicitly advising SQL `hex()`/`encode()`); integers/floats -> `JSONNumber` (rejecting NaN/Inf); driver-returned decimal strings remain strings.

### 5. Submodule Contracts and Deferred v2.1 Extensions

- **`github.com/n-r-w/itestkit/grpc/v2`:**
  - Updates imports to `github.com/n-r-w/itestkit/v2` and `encoding/json/v2` / `jsontext.Value`.
  - Relocates `internal/protojsonview` -> `grpc/internal/protojsonview`.
  - Updates `StatusCodec` and `ErrorInspector` to return validated gRPC code strings (`string`), adding explicit compile-time interface assertions.
  - Adds `NormalizeProtoMessageWithOptions(msg proto.Message, opts protojson.MarshalOptions) (any, error)` — applies caller-supplied `opts` verbatim (retaining `NormalizeProtoMessage` with `UseProtoNames: true`), decodes output via core `DecodeExpectedJSON`, and preserves protobuf 64-bit integer strings as strings.
  - Adds pointer-constrained unary registration helpers:
    ```go
    func NewUnarySpec[
        Req any, Resp any, C any,
        PReq interface{ *Req; proto.Message },
        PResp interface{ *Resp; proto.Message },
    ](
        handlerName string,
        invoke func(context.Context, C, PReq) (PResp, error),
        normalize func(PResp) (any, error),
    ) HandlerSpec[C]
    ```
    plus `NewUnaryClientSpec` accepting generated variadic gRPC client signatures (`func(context.Context, PReq, ...grpc.CallOption) (PResp, error)` via a client-extractor closure) so callers can register generated gRPC methods directly without factory or call-option wrapper boilerplate.
  - Adds `NormalizeValue(value any) (any, error)` converting composite Go structs/maps/slices containing nested `proto.Message` fields into a **JSON-tag-aware** lossless JSON projection (using `json` struct tags rather than Go field names, with cycle detection and typed-nil proto handling).
  - Retains `NewHandlerSpec`, `NewRegistry`, `DecodeProtoJSON`, `DecodeProtoJSONWithGoogleDateStrings`, `NormalizeProtoMessage`, and `grpc/bufconn`.
- **`github.com/n-r-w/itestkit/v2/queue/itest` + `github.com/n-r-w/itestkit/queue/kafka/v2`:**
  - `queue/itest` (root module, zero heavy deps) provides separate composable registries `NewInboundRegistry[C InboundHarness]()` and `NewOutboundRegistry[C OutboundHarness]()` (combinable via `ComposeRegistries`, or convenience `NewRegistry` for outbound):
    - `InboundHarness`: `PublishMessage(ctx context.Context, req PublishRequest) (PublishResult, error)` and `PublishBatch(ctx context.Context, reqs []PublishRequest) ([]PublishResult, error)`.
    - `PublishRequest`: `{ "topic": string, "key"?: string, "headers"?: map[string]string, "payload"?: jsontext.Value, "raw_payload"?: string }`.
    - `PublishResult`: `{ "topic": string, "partition"?: int32, "offset"?: int64, "metadata"?: map[string]any }` (`partition` and `offset` are optional pointers so non-partitioned or in-memory brokers do not fabricate fake values).
    - Preset handlers: `PublishMessage` (returns `PublishResult`) and `PublishBatch` (returns `{"records": []PublishResult}`, preserving request order and failing immediately on partial batch error without hidden retries).
  - `queue/kafka/v2` (nested submodule replacing `queue/kafkaproducer`) supports both inbound consumer publishing and outbound producer verification over one shared Kafka testcontainer + Sarama harness:
    - Suite options (`WithClusterID`, container image config).
    - Kafka-specific `EnsureTopics(ctx context.Context, logicalNames ...string) (map[string]string, error)` on `*kafka.Harness` (not on broker-agnostic `InboundHarness`), provisioning per-case isolated physical topics via Sarama `ClusterAdmin` before starting the SUT consumer.
    - Guarantees unique per-case namespaces (preventing lossy-sanitization collisions such as `Case A/B` vs `Case A B` by appending a unique case suffix).
    - Updates internal `messageWriter` so Sarama `SyncProducer.SendMessage` returns `(partition int32, offset int64, err error)` populated into `PublishResult` (returning logical topic name in `PublishResult.Topic` and physical topic in `Metadata` if needed).
    - Documents indeterminate publication on context cancellation (`runWithContext`) and keeps `CleanupBroker` focused on closing clients/readers while suite teardown removes the container.
    - Moves generated mocks to `*_mock_test.go`.
- **Deferred `v2.1` seams (out of `v2.0` scope):**
  - **`github.com/n-r-w/itestkit/mcp/v2`:** Multi-session `modelcontextprotocol/go-sdk` client registry with injectable transport/`exec.Cmd` factory, `ListTools` (opt-in `strip_descriptions`), `ListToolAnnotations`, `ListPrompts`/`GetPrompt`, `CallTool` (pluggable response validator/normalizer hook + `protocol_error`), async `Begin`/`Finish`/`Cancel`, `AwaitProgress`, and raw stdio EOF disconnect probe.
  - **`github.com/n-r-w/itestkit/v2/proc`:** Narrowed to genuinely reusable, consumer-validated process helpers (such as external process supervision and `ForkLock`-safe executable writing) behind explicit `//go:build unix` constraints with defined FIFO close/EOF semantics; application-specific binary builders or shell scripts stay in consumers unless shared demand is demonstrated.

### 6. Key Design Decisions

- **DEC.01 (Multi-module split on heavy SDKs + isolated examples module):** Split `grpc/v2`, `queue/kafka/v2`, and later `mcp/v2` into nested Go modules with `/v2` suffixes, and place documentation examples in a separate non-released `docs/itestkit/examples/go.mod` so root `go.mod` stays permanently clean.
- **DEC.02 (String status codes with load-owned `StatusCodec` and `ifaceguard` library-default exceptions):** Dropping generic `S comparable` simplifies all core signatures; `WithStatusCodec` lives on `LoadCases` (storing `SuccessCode` on `Case[C]`), while library-provided defaults (`AlwaysOKStatus`, `NoopLifecycle`, `MapRegistry`) are explicitly allowlisted in `ifaceguard.cfg`.
- **DEC.03 (Unified `httpkit` replacing `httpserver` with opt-in `media_type`):** One deterministic 8-step request pipeline and response schema across both in-process and live transports prevents divergent HTTP fixture dialects while preserving `v1` exact response shapes by default.
- **DEC.04 (Step-level `expect` and `expect_error` with strict failure provenance):** Putting `expect` and `expect_error` directly on `Step` eliminates `Verify`/twin `Check*` boilerplate and enables error-path side-effect verification while strictly isolating invocation errors from framework/cleanup/timeout failures.
- **DEC.05 (Two-stage normalized `stepOutputs` with non-destructive normalization):** `Invoke -> NormalizeResponse -> NormalizeJSONValue` ensures templates, matchers, and dumps observe one consistent JSON projection; handlers must not destructively overwrite fields referenced by downstream templates.
- **DEC.06 (Polynomial bipartite matching for `$unordered`/`$contains_items`):** Guarantees polynomial matching and deterministic diagnostics without prescribing a single internal algorithm.
- **DEC.07 (Non-generic `CaseInfo` for `WithCaseSkip`):** Keeps `RunCasesOption` non-generic and composable.
- **DEC.08 (Go 1.27, `encoding/json/v2`, and current dependencies):** Targets Go 1.27+, replaces library `encoding/json` v1 usage with `encoding/json/v2` + `encoding/json/jsontext`, and upgrades all direct dependencies (including `cenkalti/backoff/v7`) to current stable releases.
- **DEC.09 (Bidirectional `queue/kafka/v2` + broker-agnostic `queue/itest.InboundHarness`):** Consolidates inbound and outbound Kafka testing under `queue/kafka/v2` while keeping `PublishResult` partition/offset fields optional and `EnsureTopics` Kafka-specific.
- **DEC.10 (Keep `testcalendar` in root `itestkit/v2`):** High adoption across business services (50%–93% of cases) with zero incremental transitive modules justifies keeping `testcalendar` in root.
- **DEC.11 (Durable `JSONNumber` with lexical equality):** Owned `type JSONNumber string` copied from `jsontext.Decoder` preserves exact numeric precision across all JSON boundaries and maintains `v1`'s strict lexical equality (`1 != 1.0`).

## Performance and Resource Considerations

- **Reduced per-case latency:** `httpkit.WaitForHTTPState` wakes on SSE invalidation frames rather than sleeping on fixed `await` intervals, cutting wait latency on asynchronous UI/state suites.
- **Per-step projection overhead:** Running `NormalizeResponse` + `NormalizeJSONValue` once per step adds microseconds per step and eliminates repeated marshal/decode round-trips inside custom handlers and templates.
- **SSE stream lifecycle:** `SSEStreams` owns a case-lifetime context and mutex-synchronized `context.AfterFunc` deadline guards, guaranteeing immediate cancellation on timeout without racing against healthy or reopened streams, and `t.Cleanup` prevents leaked sockets or goroutines.
- **Array matchers:** Polynomial bipartite matching bounds `$unordered` and `$contains_items` cleanly for integration fixture arrays.
- **Database and Kafka resources:** `sqlcheck`'s per-invocation `AcquireSQLDB` + ordered row-close-before-release contract avoids holding idle SQLite file locks while supporting pooled client-server DBs. `queue/kafka/v2` shares one Kafka testcontainer per suite with unique per-case namespaces.

## Rollout and Data Migration

### Multi-Module Release Order

Because `grpc/v2`, `queue/kafka/v2`, and `docs/itestkit/examples` depend on `github.com/n-r-w/itestkit/v2`:

1. Keep `v1.6.x` on its existing tag (and an optional `v1` maintenance branch if security patches are needed); develop `v2` on branch `v2` (merging to `main` for `v2.0.0`).
2. During development, use a temporary local workspace (`go.work`) for joint editing and cross-module runs, while verifying root isolation with `GOWORK=off`.
3. Optional pre-release validation follows strict root-first ordering: tag `v2.0.0-rc.1` -> pin in `grpc/go.mod`, `queue/kafka/go.mod`, and `docs/itestkit/examples/go.mod` -> tag `grpc/v2.0.0-rc.1` and `queue/kafka/v2.0.0-rc.1` -> run consumer dry runs.
4. Final `v2.0.0` release:
   - Step A: Verify root independently (`GOWORK=off go test -race ./...`, `golangci-lint`, `ifaceguard`, `go list -deps ./...`, `go list -m all`), tag and push `v2.0.0`.
   - Step B: Pin `require github.com/n-r-w/itestkit/v2 v2.0.0` in `grpc/go.mod` and `queue/kafka/go.mod` (zero `replace` directives), run `go mod tidy`, verify each module with `GOWORK=off` (including `-tags=integration` for Kafka with Docker), commit final manifests, and tag `grpc/v2.0.0` and `queue/kafka/v2.0.0`.
   - Step C: Pin published `v2.0.0` modules in `docs/itestkit/examples/go.mod`, verify examples independently with `GOWORK=off`, and verify clean installation from a fresh external consumer module.
5. Subsequent `v2.1.0` adds narrowed `proc` in root (if validated) and tags `mcp/v2.0.0` referencing `itestkit/v2 v2.0.0+`.

### Breaking Changes from `v1.6.0` to `v2.0.0`

| Area | `v1.6.0` | `v2.0.0` |
|---|---|---|
| Root import path | `github.com/n-r-w/itestkit` | `github.com/n-r-w/itestkit/v2` |
| Heavy adapters | `.../itestkit/grpc`, `.../itestkit/queue/kafkaproducer` | Separate modules: `.../itestkit/grpc/v2`, `.../itestkit/queue/kafka/v2` |
| Examples module | Part of root module | Separate non-released `docs/itestkit/examples/go.mod` |
| HTTP package | `.../itestkit/httpserver` | `.../itestkit/v2/httpkit` (opt-in `capture_media_type`, `QueryValues`, auth/base64 hooks) |
| Status & lifecycle API | `Case[C, S]`, `StatusCodec[S]`, `ErrorInspector[S]` required args | `Case[C]`, `string`-based `WithStatusCodec` on `LoadCases` + `WithErrorInspector` on `RunCases` (default `AlwaysOKStatus`), `NoopLifecycle` |
| Go toolchain & JSON | `go 1.26.0`, `encoding/json` (`json.RawMessage`, `json.Number`), `backoff/v5` | `go 1.27`, `encoding/json/v2` + `jsontext.Value` + `JSONNumber`, `backoff/v7`, all direct dependencies updated to current stable versions |
| `stepOutputs` contract | Stored raw `Invoke` output | Stores canonical JSON projection of `NormalizeResponse`; handlers must not destructively overwrite fields referenced by `{{steps...}}` |
| Step IDs | Allowed `.` in step IDs | Rejects `.` in step IDs at load time for unambiguous template paths |
| Removed public symbols | `HarnessFactory[C]`, exported `Mock*` in non-test files, core proto auto-normalization | Unexported harness adapter; `*_mock_test.go`; proto normalization owned by `grpc/v2` |

### Reference Consumer Migration Summary

- **`subfleet`:** Delete ~700 LOC in `v2.0` (`steps_test.go` adapter/verify, `status{}`, `operator/{http,streams,wait}.go`, `harness/sqlite.go` query/exec, `RequireBuiltDaemon` -> `Case.Labels`), fold 2,174 `Verify` steps into `step.expect`, replace 313 HTTP path fields and 314 SQLite `||` concatenations. Follow-up in `v2.1`: migrate `tests/internal/mcp/` onto `mcp/v2` and reusable process primitives onto `proc`.
- **`gamepult`:** Delete ~3,000+ LOC (`final_assert_support_test.go` + `final_assert_helpers_test.go` 896 LOC, 90 4-method handler wrappers, `provider_httpmock_handlers_test.go` 215 LOC -> multi-target `httpmock`, `http_handlers_test.go` wrapper -> `httpkit` `WithAuthScheme` + `raw_body_base64`, `codec_test.go` 60 LOC, `join_text_handler_test.go` + 510 `path_segments`, profile-splitting `prepare` steps -> `Case.Labels`), preserving all 977 exact HTTP assertions unchanged via opt-in `media_type`.
- **`new-calc-price`:** Replace ~250 LOC custom Kafka container/topic/publish code with `queue/kafka/v2` + `queue/itest`, delete `consumer/codec.go` + `handler_builder.go` + `apiHandlerRegistry` (~230 LOC) via `JSONHandler` + `ComposeRegistries` + `AlwaysOKStatus`, drop 110 redundant `retry` tuples and 69 dummy `{"state":"matched"}` asserts, simplify `response_normalizer.go` via `NormalizeProtoMessageWithOptions`, and keep MongoDB ExtJSON `{"$date": ...}` intact via allowlist matcher parsing.
- **`cp-gateway`:** Delete ~400 LOC of 4-method handler/decode boilerplate via `JSONHandler`/`NewUnarySpec`, replace `SuiteLifecycle` boilerplate with `NoopLifecycle()`, adopt `step.expect` + `step.expect_error` so error cases verify `VerifyExternalCalls` and `VerifySearchReports` drops duplicate payloads, and adjust `SearchV2.NormalizeResponse` to keep raw `code` string alongside a sibling decoded field before enabling `v2`.

## Security Considerations

- **No production exposure:** `itestkit` is a test-only library operating on trusted, repository-controlled fixtures; no production trust boundaries are introduced.
- **Reduced supply-chain exposure:** Moving `docker/docker`, `testcontainers-go`, `sarama`, `grpc`, examples, and later `modelcontextprotocol/go-sdk` out of the root `go.mod` eliminates unrelated dependency exposure in module-level SBOM and CVE scans of consumers that do not use those transports.
- **Segment escaping vs traversal:** `path_params` performs single-pass segment escaping (`url.PathEscape` with consistent `URL.Path`/`URL.RawPath`) to avoid malformed paths and double-escaping; it is not a general path-traversal defense against explicit dot segments (`.`/`..`).
- **Disclosure testing:** String-based `$not_contains` provides first-class negative assertions to verify that secrets, tokens, or private fixture paths do not leak into public responses or error messages.

## Overengineering and Overspecification Considerations

**Justified complexity:**

- **Multi-module split (3 released modules in `v2.0` + 1 non-released examples module):** Justified by measured dependency bloat (80+ indirect modules in `v1.6.0/go.mod`) across heterogeneous consumer repos; isolating examples prevents reverse dependency leaks back into root `go.mod`.
- **Durable `JSONNumber` + failure provenance separation:** Directly prevents silent false-positive tests (64-bit integer rounding and cleanup/timeout errors satisfying `expect_error`).
- **Step-level `expect` / `expect_error` + dual-transport `httpkit` + multi-target `httpmock` + bidirectional `queue/kafka/v2`:** Each closes multi-hundred-LOC duplication observed across real consumer suites without adding heavy dependencies to root.

**Deliberately omitted (out of scope to avoid overengineering):**

- **Declarative JSONC matrix/macro DSL and case-level `vars`:** Complex parameterized cases remain cleaner and type-safe in Go via `CaseSource` / `fstest.MapFS` + `LoadCasesFromSources`.
- **Database-specific ORM/MongoDB snapshot presets and SQL transaction managers:** Domain query joins, `withAllCollections()` invariants, `pgxpool` custom arrays, and multi-step transactions belong in service harnesses rather than `sqlcheck`.
- **Declarative outbound gRPC mock (`grpcmock`):** Observed in only one repository (`cp-gateway`); keep as a deferred candidate for `grpc/v2.1+` if a second gRPC orchestrator needs it.
- **Raw TCP wire capture subsystem:** `httpkit` wire inspection stays bounded to observable `net/http` metadata and entity bytes.
- **Generic scripted JSON-RPC/stdio/PTY mock peers and niche handlers:** Driver fakes, OpenAPI validation (`kin-openapi`), SMTP capture, `httpmock` multipart-to-JSON, `httpkit.Request.url`, `fssteps`, and `gitfixture` remain out of `itestkit`.
- **Speculative `proc` utilities:** Deferred `v2.1` `proc` scope is intentionally restricted to reusable process helpers validated across more than one harness rather than collecting one project's build/shell scripts.

**Implementation details deliberately left to the implementer:**

- Internal file splitting and unexported helper names inside core, `httpkit`, `httpmock`, `sqlcheck`, `grpc/v2`, and `queue/kafka/v2` (subject to `.golangci.yml` and `ifaceguard.cfg`).
- Specific polynomial bipartite matching algorithm for `$unordered`/`$contains_items` (must be polynomial and deterministic).
- Exact diagnostic text layout for diffs, `WaitForHTTPState`, and `await` timeout summaries (must include last error/mismatch and attempt/event diagnostics).
- Exact `taskfile.yml` command structure so long as it runs per-module `test`, `lint`, `ifaceguard`, and `GOWORK=off` dependency checks across every module.

## Open Questions

No open questions.

## References

- [README.md](../../../README.md) — Current `itestkit` `v1.6.0` overview and API reference.
- [docs/itestkit/SKILL.md](../../itestkit/SKILL.md) and [docs/itestkit/assets/components.md](../../itestkit/assets/components.md) — Current component guidelines and fixture contracts.
- [go.mod](../../../go.mod) — Current `v1.6.0` dependency graph (80+ indirect modules).
- [ifaceguard.cfg](../../../ifaceguard.cfg) and [.golangci.yml](../../../.golangci.yml) — Interface ownership and linter constraints enforced across the repository.
- [delivery-plan.md](delivery-plan.md) — Phased implementation and multi-module release plan for `itestkit v2`.
