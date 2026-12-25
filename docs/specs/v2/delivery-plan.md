# Delivery Plan: itestkit v2

Phased implementation and multi-module release plan for `github.com/n-r-w/itestkit/v2` (`v2.0.0` core + stdlib/lightweight presets + heavy-adapter submodule extraction + isolated examples module, followed by deferred `v2.1` additions for `mcp/v2` and narrowed `proc` helpers).

## Key definitions and abbreviations

- **Core (`itestkit/v2`):** Root module `github.com/n-r-w/itestkit/v2` containing the JSONC runner, loader, `JSONNumber`, template engine, matchers, and stdlib/lightweight preset packages.
- **Nested submodule:** Independent Go module under a subdirectory (`grpc/go.mod` -> `github.com/n-r-w/itestkit/grpc/v2`, `queue/kafka/go.mod` -> `github.com/n-r-w/itestkit/queue/kafka/v2`) with its own `go.mod` and version tag.
- **Examples module:** Non-released module `docs/itestkit/examples/go.mod` isolating example packages from root `go.mod`.
- **MVS:** Go Minimal Version Selection module graph (`go list -m all`).
- **SSE:** Server-Sent Events (`text/event-stream`).

## Delivery Strategy

See [Technical Solution: itestkit v2 — Rollout and Data Migration](technical-solution.md#rollout-and-data-migration).

## Main Changes

1. Establish multi-module boundaries upfront (`UNT.01A`): isolate `docs/itestkit/examples/go.mod`, initialize `grpc/go.mod` and `queue/kafka/go.mod` skeletons with a temporary dev `go.work`, upgrade toolchain to Go 1.27 + latest stable dependencies (`cenkalti/backoff/v7`), update `ifaceguard.cfg` (library-default interface allowlist and `*_mock_test.go` exclusions), relocate root protobuf tests/packages, update `taskfile.yml` for multi-module verification with pinned tooling, and remove cross-package root mock test dependencies.
2. Redesign core `v2` engine (`UNT.01B`): `encoding/json/v2` + `jsontext.Value` + `JSONNumber` (lexical equality), two-stage normalized `stepOutputs`, strict failure-provenance separation, `step.expect` + `step.expect_error` + 6-cell expectation matrix, `await` retry policies (disabling `backoff/v7`'s 15-minute ceiling), single-pass inline template scanner, five new allowlist matchers (with string-only `$not_contains`), `Case.Labels` + `WithCaseSkip`, `AlwaysOKStatus`, `NoopLifecycle`, typed `JSONHandler`/`BindComponent` with inferred response types, `ComposeRegistries`, and `LoadCasesFromSources`.
3. Update root presets (`UNT.01C`): multi-target `httpmock` dispatch (with unplanned-server guard), broker-agnostic inbound `queue/itest` presets (optional `Partition`/`Offset`), and `testcalendar` `v2` migration.
4. Execute four parallel vertical slices (`UNT.02`–`UNT.05`): unified `httpkit` replacing `httpserver`, stdlib `sqlcheck`, `grpc/v2` submodule (`NewUnarySpec`, `NewUnaryClientSpec`, `NormalizeProtoMessageWithOptions`, `NormalizeValue`), and bidirectional `queue/kafka/v2` submodule replacing `queue/kafkaproducer`.
5. Complete cross-module verification, docs, examples, RC dry run, and ordered `v2.0.0` publication (`UNT.06`), followed by separate `v2.1` delivery (`UNT.07`) for `mcp/v2` and narrowed `proc` helpers.

## Entities and Invariants

See [Technical Solution: itestkit v2 — Proposed Solution](technical-solution.md#proposed-solution) (Sections 1–5).

## New Folders and Components

See [Technical Solution: itestkit v2 — Module Topology and Dependency Boundaries](technical-solution.md#1-module-topology-and-dependency-boundaries) and Sections 3–5.

## Backward Compatibility

No backward compatibility with `v1` import paths or removed APIs. `v1.6.0` remains available on its existing tag (and an optional `v1` maintenance branch if security patches are ever required); all `v2` modules use `/v2` module paths so consumers can migrate incrementally without import collisions.

## Order of Work

1. **Step 1 (`UNT.01A`):** Shared module-topology & tooling prerequisite — isolate `docs/itestkit/examples/go.mod`, scaffold `grpc/go.mod` and `queue/kafka/go.mod` + `go.work`, bump `go 1.27` and direct deps, relocate root protobuf tests/`protojsonview`, update `ifaceguard.cfg` and `taskfile.yml`, move mocks to `*_mock_test.go`, and decouple `queue/itest/handlers_test.go` from `itestkit.NewMockHandler`.
2. **Step 2 (`UNT.01B`):** Implement core `v2` engine (`JSONNumber`, `encoding/json/v2`, failure provenance, `step.expect`/`step.expect_error`/`await`, inline templates, matchers, `JSONHandler`/`BindComponent`/`ComposeRegistries`/`LoadCasesFromSources`, `Case.Labels`/`WithCaseSkip`). Run independent behavioral assessment on the fixed `UNT.01B` revision.
3. **Step 3 (`UNT.01C`):** Implement root preset upgrades (`httpmock` multi-target dispatch, `queue/itest` `InboundHarness` + `NewInboundRegistry`/`NewOutboundRegistry`, `testcalendar` `v2`).
4. **Steps 4–7 (parallel vertical slices after `UNT.01B`, with `UNT.05` also waiting on `UNT.01C`):**
   - `UNT.02`: Implement `httpkit` (dual-transport HTTP, auth signing, `raw_body_base64`, wire, NDJSON, SSE, `WaitForHTTPState`) and remove `httpserver`.
   - `UNT.03`: Implement `sqlcheck` (`ExecSQL`, `QuerySQL`, `StaticDB`).
   - `UNT.04`: Complete `grpc/v2` (`StatusCodec`/`ErrorInspector`, `NormalizeProtoMessageWithOptions`, `NewUnarySpec`/`NewUnaryClientSpec`, `NormalizeValue`).
   - `UNT.05`: Complete bidirectional `queue/kafka/v2` (`EnsureTopics`, `WithClusterID`, `InboundHarness` + `OutboundHarness`, unique case namespaces, `*_mock_test.go`) and remove `queue/kafkaproducer`.
5. **Step 8 (`UNT.06`):** Final multi-module `GOWORK=off` isolation checks, Docker-enabled Kafka integration gate, docs (`README.md`, `SKILL.md`, `components.md`), `docs/itestkit/examples` updates, optional RC dry run on reference consumers, ordered `v2.0.0` release tagging (`v2.0.0` -> `grpc/v2.0.0` & `queue/kafka/v2.0.0`), and clean-consumer smoke test.
6. **Step 9 (`UNT.07`, separate post-`v2.0.0` delivery):** Implement `mcp/v2` submodule and narrowed `proc` helpers, update docs/examples, and publish `v2.1.0` + `mcp/v2.0.0`.

### Delivery Boundaries

Two release boundaries separate the core platform break from additive ecosystem adapters:

- **Delivery A (`v2.0.0` + `grpc/v2.0.0` + `queue/kafka/v2.0.0`):** Units `UNT.01A` through `UNT.06` ship together as one coordinated major release because module splits, examples isolation, core signature changes, `httpserver` -> `httpkit` replacement, and `queue/kafkaproducer` -> `queue/kafka` consolidation are breaking and must land coherently before consumer migration.
- **Delivery B (`v2.1.0` + `mcp/v2.0.0`):** Unit `UNT.07` ships independently after Delivery A is published and validated on real consumers.

```mermaid
---
config:
  layout: elk
  flowchart:
    wrappingWidth: 700
    htmlLabels: true
---
flowchart TD
  subgraph delA["Delivery A: v2.0.0 Release"]
    direction TB
    U1A["`**UNT.01A**
    Module split, examples/go.mod,
    Go 1.27 & multi-module tooling`"]
    U1B["`**UNT.01B**
    Core v2 engine, JSONNumber,
    expect/expect_error & templates`"]
    U1C["`**UNT.01C**
    httpmock multi-target,
    queue/itest & testcalendar`"]
    U2["`**UNT.02**
    httpkit
    HTTP + auth + wire + SSE`"]
    U3["`**UNT.03**
    sqlcheck
    database/sql preset`"]
    U4["`**UNT.04**
    grpc/v2
    nested submodule`"]
    U5["`**UNT.05**
    queue/kafka/v2
    bidirectional submodule`"]
    U6["`**UNT.06**
    GOWORK=off checks, docs,
    examples & v2.0.0 release`"]

    U1A --> U1B
    U1B --> U1C
    U1B --> U2
    U1B --> U3
    U1B --> U4
    U1C --> U5
    U2 --> U6
    U3 --> U6
    U4 --> U6
    U5 --> U6
  end

  subgraph delB["Delivery B: v2.1.0 Follow-Up"]
    direction TB
    U7["`**UNT.07**
    mcp/v2 submodule &
    narrowed proc package`"]
  end

  U6 --> U7
```

## Overengineering and Overspecification Considerations

- Splitting initial work into `UNT.01A` (module topology & tooling), `UNT.01B` (core engine), and `UNT.01C` (root presets) guarantees that `UNT.01B` is reviewable as a cohesive core revision without being blocked by `httpserver` removal or heavy-adapter extraction, while unblocking `UNT.02`, `UNT.03`, and `UNT.04` in parallel immediately after `UNT.01B`.
- Isolating `docs/itestkit/examples/go.mod` in `UNT.01A` avoids wasting time debugging circular module dependencies at release time.
- Internal file decomposition and test table layouts within each unit are left to the implementer so long as exported APIs, JSONC contracts, `ifaceguard.cfg`, and `.golangci.yml` checks are satisfied.

## Deliveries

### Unit UNT.01A: Module Skeleton, Examples Isolation, Go 1.27 Baseline, and Multi-Module Tooling

#### Goal
Establish clean physical module boundaries, isolate documentation examples, configure `go 1.27` and updated dependencies, and make multi-module test/lint tooling operational before core engine rewrites begin.

#### Work
- Create non-released `docs/itestkit/examples/go.mod` so example packages no longer belong to root `go.mod`.
- Initialize `grpc/go.mod` (`github.com/n-r-w/itestkit/grpc/v2`), `queue/kafka/go.mod` (`github.com/n-r-w/itestkit/queue/kafka/v2`, relocating `queue/kafkaproducer/`), and root `go.mod` (`github.com/n-r-w/itestkit/v2`, `go 1.27`), plus a temporary local dev `go.work` (gitignored or explicitly excluded from final release checks).
- Relocate `internal/protojsonview` -> `grpc/internal/protojsonview` and move protobuf reflection tests out of root `runner_test.go` into `grpc/`.
- Update root `go.mod` direct dependencies (`cenkalti/backoff/v7`, latest `testify`, `x/sync`, `go-cmp`, `go-difflib`, `hujson`) and remove `google.golang.org/protobuf`, `grpc`, `sarama`, and `testcontainers-go` from root `go.mod`.
- Update `ifaceguard.cfg` to allowlist library-default interfaces (`HandlerRegistry`, `StatusCodec`, `ErrorInspector`, `SuiteLifecycle`) and exclude `.*_mock_test\.go$`.
- Move `interfaces_mock.go`, `queue/itest/interfaces_mock.go`, and `queue/kafka/interfaces_mock.go` to `*_mock_test.go`; replace `queue/itest/handlers_test.go`'s cross-package `itestkit.NewMockHandler` with a local test stub; add `tool go.uber.org/mock/mockgen` to `queue/kafka/go.mod`.
- Update `taskfile.yml` to run per-module `test`, `golangci-lint`, and `ifaceguard` from each module's directory using explicit config paths and a pinned `ifaceguard` tool (instead of `go install ...@latest`).

#### Requirements for the performer
- Go multi-module workspace/tidy mechanics, `ifaceguard.cfg`, and `taskfile.yml`.

#### Verification
- Verify `GOWORK=off go list -deps ./...` on root (excluding not-yet-migrated `httpserver` if temporarily retained until `UNT.02`) shows zero `google.golang.org/protobuf`, `google.golang.org/grpc`, `IBM/sarama`, `testcontainers-go`, or `go.uber.org/mock/gomock` in non-test packages.
- Verify `task lint` and `task test` execute per module without silently skipping nested modules.

#### Exit criteria
- All four `go.mod` files (`.`, `grpc`, `queue/kafka`, `docs/itestkit/examples`) exist with valid `go 1.27` module paths.
- Root `go.mod` has zero heavy SDK requirements (`protobuf`, `grpc`, `sarama`, `testcontainers-go`).
- `ifaceguard.cfg` and `taskfile.yml` are updated and validated.

#### Relation
- Single owner of module manifests, `go.work`, `ifaceguard.cfg`, and `taskfile.yml`; prerequisite for `UNT.01B` and all downstream units.

#### Risks
- **Temporary compile breakage in `httpserver` or `docs/itestkit/examples` during core refactor:** Impact: LOW. Mitigation: migrate `httpserver` in `UNT.02` immediately after `UNT.01B` and update examples in `UNT.06`, keeping `UNT.01A` and `UNT.01B` checks explicitly scoped to active packages.

---

### Unit UNT.01B: Core v2 Engine, `JSONNumber`, Expectations, and Templates

#### Goal
Deliver the complete `github.com/n-r-w/itestkit/v2` core engine contract specified in [Technical Solution: itestkit v2 — Section 2](technical-solution.md#2-core-engine-redesign).

#### Behavior
- `LoadCases` and `LoadCasesFromSources` parse fixtures using `WithStatusCodec` (default `AlwaysOKStatus()`) and `WithDefaultAwaitRetry`, rejecting `.` in step IDs and validating explicit field presence (omitted vs `null` vs `0`).
- `RunCases` accepts `WithErrorInspector`, `WithCaseSkip`, and existing parallelism options (`WithParallelismLimiter`, `WithParallelismLimit`, `WithParallelCases`, `WithContinueOnFailure`), and `NoopLifecycle()` provides a zero-boilerplate `SuiteLifecycle[struct{}]`.
- `JSONHandler[C, Req, Resp]` and `BindComponent[C, Sub, Req, Resp]` adapt typed functions returning `(Resp, error)`; `ComposeRegistries` merges registries with fail-fast duplicate checks.
- `JSONNumber` + `DecodeExpectedJSON` + `NormalizeJSONValue` + `MatchExpectedJSON` share one lossless JSON tree and lexical equality (`1 != 1.0`) built purely on `encoding/json/v2` and `encoding/json/jsontext`.
- `step.expect` (+ `expect_mode`), `step.expect_error`, `await` retry-until-match (disabling `backoff/v7`'s 15-minute ceiling and preserving legacy post-deadline final probe only for non-`expect_error` awaits), and `assert.response` obey strict failure provenance and the 6-cell expectation matrix.
- Two-stage `stepOutputs` (`NormalizeResponse` -> `NormalizeJSONValue`) backs the single-pass inline template scanner (handling scalar interpolation, non-`steps.` literals, `\{\{steps.` escaping, fixture-authored matcher safety, and matcher-argument interpolation).
- All eleven semantic matchers (including string-only `$not_contains`, `$contains`, polynomial `$unordered`/`$contains_items`, and `$json`) use strict allowlist recognition preserving unknown `$`-keys such as MongoDB `{"$date": "..."}`.

#### Work
- Refactor `interfaces.go`, `models.go`, `dto.go`, `loader.go`, `runner.go`, `request_template.go`, `expected_json.go`, `strict_json.go`, `registry_map.go`, and add `json_number.go`, `json_handler.go`, `status.go`, `lifecycle.go`.
- Audit all core DTO tags for `encoding/json/v2` (`omitzero` vs `omitempty`, deterministic dump/diff key ordering, nil vs empty collections).
- Remove core protobuf reflection (`containsProtoMessage`, `normalizeProtoMessageValue`) and exported `HarnessFactory[C]`.
- Add comprehensive unit tests covering every item in the core acceptance matrix (64-bit integer preservation `9007199254740993`, `1` vs `1.0`, `expect_error` + failing cleanup, `await` timeout vs `expect_error: DeadlineExceeded`, mismatched `expect_error` + matching `assert.code`, explicit `null` vs omitted, `google.type.Date`-style custom `DecodeExpectedResponse` across static/templated exact expectations, injected `{"$present": true}` response data treated literally, `$date`/`$oid` preservation, nested `$unordered` duplicate items, and `ITESTKIT_RESPONSE_DUMP` on outputless steps).

#### Requirements for the performer
- Deep mastery of `itestkit` core (`runner.go`, `loader.go`, `request_template.go`, `expected_json.go`), Go 1.27 `encoding/json/v2` + `jsontext.Decoder`, `backoff/v7`, and `.golangci.yml` / `ifaceguard.cfg`.

#### Verification
- `go test -race .` passes all core unit tests.
- Source scan verifies zero direct `encoding/json` v1 imports in root `.go` files.
- `golangci-lint` and `ifaceguard` pass on root package `.`.
- Independent behavioral assessment runs on the fixed `UNT.01B` revision while downstream units begin.

#### Exit criteria
- All core unit tests pass with `-race`; `golangci-lint` and `ifaceguard` report zero issues on `.`.
- No direct `encoding/json` v1, `protobuf`, or non-test `gomock` imports in `.`.

#### Relation
- Depends on `UNT.01A`.
- Unblocks `UNT.01C`, `UNT.02`, `UNT.03`, and `UNT.04` in parallel.

#### Risks
- **Subtle `encoding/json/v2` struct tag regressions (`omitempty` vs `omitzero`):** Impact: MEDIUM. Mitigation: explicitly table-test JSON projections for zero values, `null`, empty slices, and omitted fields.

---

### Unit UNT.01C: Root Presets — Multi-Target `httpmock`, Inbound `queue/itest`, and `testcalendar`

#### Goal
Upgrade existing root-module presets (`httpmock`, `queue/probe`, `queue/itest`, `testcalendar`) to `v2` core contracts, `encoding/json/v2`, `JSONNumber`, multi-target `httpmock`, and broker-agnostic inbound queue publishing.

#### Behavior
- `httpmock.NewRegistry[C any]()` dispatches by optional `"target"` (`HTTPMockByName`) or default `HTTPMock()`, keeps `target` in fixture request envelopes rather than `Plan`, rejects duplicate names when registering custom handlers, and fails `Verify`/`Await` explicitly on unplanned servers.
- `queue/itest` exposes separate `NewInboundRegistry[C InboundHarness]()` (`PublishMessage`, `PublishBatch` with optional `Partition`/`Offset` in `PublishResult`) and `NewOutboundRegistry[C OutboundHarness]()` (composable via `ComposeRegistries`).
- `testcalendar` runs cleanly under `v2` imports and documents its `hujson` macro-preprocessing boundary.

#### Work
- Migrate `httpmock/`, `queue/probe/`, `queue/itest/`, and `testcalendar/` to `v2` imports, `encoding/json/v2`, `jsontext.Value`, and `JSONNumber` (consolidating lossless JSON decoding via core).
- Implement `httpmock` multi-target request envelopes, `HTTPMockByName`, and `planned` flag check on `Server.Verify`/`Await`.
- Implement `queue/itest` `InboundHarness`, `PublishRequest`, `PublishResult`, `PublishMessage`, `PublishBatch`, and `NewInboundRegistry`/`NewOutboundRegistry`.
- Verify `queue/itest` inbound contract with an in-memory test harness (without fabricated partition/offset values).

#### Requirements for the performer
- Familiarity with `httpmock`, `queue/probe`, `queue/itest`, and `testcalendar`.

#### Verification
- `go test -race ./httpmock/... ./queue/probe/... ./queue/itest/... ./testcalendar/...` passes, covering multi-target planning/verifying (including planning A and verifying B, unplanned server failure, named-only harness), inbound single/batch publishing, `JSONNumber` preservation, and `testcalendar` wrapped vs unwrapped fixtures.
- `golangci-lint` and `ifaceguard` pass on these packages.

#### Exit criteria
- All tests for `httpmock`, `queue/probe`, `queue/itest`, and `testcalendar` pass with `-race` and zero lint/ifaceguard issues.
- Zero direct `encoding/json` v1 imports in these packages.

#### Relation
- Depends on `UNT.01B`.
- Prerequisite for `UNT.05` (`queue/kafka/v2`); edit-independent of `UNT.02`, `UNT.03`, `UNT.04` (serialize repository-wide `golangci-lint` or run with isolated per-package invocations).

#### Risks
- **Breaking existing zero-call `httpmock` tests when introducing unplanned-server checks:** Impact: MEDIUM. Mitigation: verify explicit `calls: []` sets `planned = true` while a fresh `Server` starts with `planned = false`, and test both states explicitly.

---

### Unit UNT.02: Unified HTTP and SSE Package (`httpkit`)

#### Goal
Deliver `github.com/n-r-w/itestkit/v2/httpkit` replacing `httpserver`, supporting both in-process `http.Handler` and live HTTP/auth/binary/wire/NDJSON/SSE/event-driven waits as specified in [Technical Solution: itestkit v2 — Section 3.1–3.3](technical-solution.md#3-unified-http-and-sse-package-and-multi-target-http-mock).

#### Behavior
- `NewRegistry[C any]` / `NewCallHandler[C any]` resolve `HTTPHandler()` (in-process) or `HTTPBaseURL()` + optional `HTTPClient()` (live), requiring explicit `WithInProcessTransport()` / `WithLiveTransport()` if a harness implements both.
- Executes the deterministic 8-step request pipeline (single-pass escaped `URL.Path`/`URL.RawPath`, `QueryValues`/`raw_query`, `body`/`raw_body`/`raw_body_base64`/`multipart` with `WithMultipartGenerator`, `WithDefaultHeaders`, `host`, `CookieJar`, `CSRF`, `WithAuthScheme` signing final replayable bytes with harness access).
- Preserves `v1` `httpserver.Response` exact-match shape by default (opt-in `capture_media_type` / `WithCaptureMediaType()`, opt-in `wire` fields only when `wire` is set), handles encoded vs gzip-decoded bytes cleanly, parses strict line-delimited `application/x-ndjson`, and honors `BodyNormalizer` without dropping wire metadata.
- `NewSSEStreams(t)` owns case-lifetime stream contexts with race-free mutex-guarded per-operation deadlines (`OpenSSE`, `ReadSSE`, `CloseSSE`, `WaitForHTTPState`).

#### Work
- Implement `httpkit/` and remove `httpserver/`; keep all mocks in `*_mock_test.go`.
- Port all `httpserver/handler_test.go` tests and add live loopback `httptest.Server` conformance tests covering: single-pass escaping (`a/b`, `%`, `+`, Unicode), multipart + HMAC auth signing verification on server, default/explicit headers & cookie/CSRF conflicts, custom `*http.Client` jar/redirect boundaries, identity/gzip/chunked/HEAD/empty/binary/malformed-gzip/HTTP2 wire responses, strict NDJSON line validation, SSE idle survival across steps, deadline-completion race, close + reopen under same name, EOF vs truncation, and `WaitForHTTPState` convergence + timeout diff + permanent error fail-fast.

#### Requirements for the performer
- Strong `net/http` wire, transport, URL escaping, and concurrency (`context.AfterFunc`, `-race`) expertise.

#### Verification
- `go test -race ./httpkit/...` passes all in-process and live loopback tests with zero goroutine or body leaks.
- `golangci-lint` and `ifaceguard` pass on `./httpkit/...`.

#### Exit criteria
- `httpserver/` is removed; `httpkit/` passes all tests with `-race`, zero direct `encoding/json` v1 imports, and zero new third-party dependencies in root `go.mod`.

#### Relation
- Depends on `UNT.01B`.
- Edit-independent of `UNT.01C`, `UNT.03`, `UNT.04`, `UNT.05`; serialize repository-wide `golangci-lint`/`goimports` or run package-scoped checks during parallel work.

#### Risks
- **Flaky SSE deadline-race tests under `-race`:** Impact: MEDIUM. Mitigation: coordinate handler writes via channels rather than fixed sleeps.

---

### Unit UNT.03: SQL Inspection Package (`sqlcheck`)

#### Goal
Deliver zero-dependency `github.com/n-r-w/itestkit/v2/sqlcheck` over stdlib `database/sql` as specified in [Technical Solution: itestkit v2 — Section 4](technical-solution.md#4-sql-inspection-package).

#### Behavior
- Callers implement `AcquireSQLDB(ctx) (*sql.DB, func() error, error)` or embed concrete `sqlcheck.StaticDB`.
- `ExecSQL` binds converted `args` (`JSONNumber` -> `int64`/`float64`, rejecting unrepresentable/composite values) and returns optional `rows_affected` (omitted if driver reports `RowsAffected` unsupported).
- `QuerySQL` executes queries in `"rows"` (default, rejecting duplicate column names, empty result `[]`) or `"column"` format, normalizing `NULL`, `time.Time` (`RFC3339Nano`), valid UTF-8 `[]byte` (explicit error on invalid UTF-8), numbers (`JSONNumber`), and preserving driver-returned decimal strings.
- Strictly closes `rows` before invoking `release` on every path.

#### Work
- Implement `sqlcheck/` (`provider`, `StaticDB`, `ExecSQL`, `QuerySQL`, registry, arg/result converters).
- Add unit tests using a stdlib fake `database/sql/driver` verifying bound `driver.Value` types (including 64-bit ID `9007199254740993`), duplicate column rejection, invalid UTF-8 bytes, `NULL`, `RFC3339Nano`, unsupported `RowsAffected`, ordered row-close-before-release on scan/iteration/close/release failures, and integration with core `step.expect` + `await`.

#### Requirements for the performer
- Familiarity with Go `database/sql`, `database/sql/driver` test fakes, `sqlclosecheck`, and `rowserrcheck`.

#### Verification
- `go test -race ./sqlcheck/...` passes; `go list -deps ./sqlcheck` confirms zero third-party SQL driver dependencies.
- `golangci-lint` and `ifaceguard` pass on `./sqlcheck/...`.

#### Exit criteria
- All `sqlcheck` tests pass with `-race`, zero direct `encoding/json` v1 imports, and zero new root dependencies.

#### Relation
- Depends on `UNT.01B`.
- Edit-independent of `UNT.01C`, `UNT.02`, `UNT.04`, `UNT.05`; follow shared-check serialization rules.

#### Risks
- **Driver type variance across SQLite/Postgres/MySQL:** Impact: MEDIUM. Mitigation: stick strictly to deterministic `driver.Value` conversion rules without guessing database column DDL types.

---

### Unit UNT.04: gRPC v2 Submodule (`grpc/v2`)

#### Goal
Complete nested module `github.com/n-r-w/itestkit/grpc/v2` as specified in [Technical Solution: itestkit v2 — Sections 1 & 5](technical-solution.md#5-submodule-contracts-and-deferred-v21-extensions).

#### Behavior
- `StatusCodec` and `ErrorInspector` return validated gRPC `string` code names with explicit compile-time interface assertions.
- `NewUnarySpec` (5-type-parameter pointer-constrained signature) and `NewUnaryClientSpec` (variadic `...grpc.CallOption`) register typed RPCs without manual factory closures.
- `NormalizeProtoMessageWithOptions` applies caller-supplied `protojson.MarshalOptions` verbatim (retaining `NormalizeProtoMessage` default `UseProtoNames: true`) and preserves protobuf int64 JSON strings.
- `NormalizeValue` produces a JSON-tag-aware lossless JSON projection for composite structs/maps/slices containing nested `proto.Message` values.

#### Work
- Update `grpc/*.go`, `grpc/bufconn/*.go`, and `grpc/internal/protojsonview/` to `v2`, `encoding/json/v2`, `jsontext.Value`, and `JSONNumber`.
- Implement `NormalizeProtoMessageWithOptions`, `NewUnarySpec`, `NewUnaryClientSpec`, and `NormalizeValue`.
- Port relocated protobuf composite normalization tests and add compile + runtime tests covering `NewUnarySpec`/`NewUnaryClientSpec` with generated health-service clients, `step.expect` + `step.expect_error`, `google.type.Date` hooks with sibling matchers, `EmitUnpopulated: true`, int64 string fields, typed-nil proto messages, and cycles.

#### Requirements for the performer
- Go nested-module mechanics, Go generic pointer constraints, protobuf/`protojson`, and gRPC status handling.

#### Verification
- Inside `grpc/`: `go test -race ./...`, `golangci-lint`, and `ifaceguard` pass.
- Source scan confirms zero direct `encoding/json` v1 imports in `grpc/`.

#### Exit criteria
- All `grpc/v2` and `grpc/v2/bufconn` tests pass with `-race` and zero lint/ifaceguard issues.

#### Relation
- Depends on `UNT.01B` (and `UNT.01A` module skeleton).
- Edit-independent of `UNT.01C`, `UNT.02`, `UNT.03`, `UNT.05`; touches only `grpc/`.

#### Risks
- **Regression on `DecodeProtoJSONWithGoogleDateStrings` under static/templated `step.expect`:** Impact: HIGH. Mitigation: dedicated tests covering all cells of the 6-cell expectation matrix with `google.type.Date`.

---

### Unit UNT.05: Bidirectional Kafka v2 Submodule (`queue/kafka/v2`)

#### Goal
Complete nested module `github.com/n-r-w/itestkit/queue/kafka/v2` replacing `queue/kafkaproducer` and supporting both inbound consumer publishing and outbound producer verification as specified in [Technical Solution: itestkit v2 — Sections 1 & 5](technical-solution.md#5-submodule-contracts-and-deferred-v21-extensions).

#### Behavior
- `StartSuite` supports suite options (such as `WithClusterID`); `*kafka.Harness` implements both `queue/itest.InboundHarness` (populating `Partition` and `Offset` from Sarama `SyncProducer`) and `queue/itest.OutboundHarness`, plus Kafka-specific `EnsureTopics` with collision-free unique per-case namespaces.
- Ordered `PublishBatch` returns `{records: [...]}` or fails immediately on partial batch error without hidden retries; `CleanupBroker` closes harness resources cleanly.

#### Work
- Finalize `queue/kafka/*.go` migration to `v2`, `encoding/json/v2`, `jsontext.Value`, and `JSONNumber`; ensure `queue/kafkaproducer/` is fully removed.
- Update internal `messageWriter` and generated `*_mock_test.go` mocks so Sarama `SyncProducer.SendMessage` returns `(partition, offset, err)`.
- Implement `EnsureTopics`, unique case namespace generation, `WithClusterID`, `PublishMessage`, and `PublishBatch`.
- Add unit tests for inbound/outbound paths, colliding case names (`Case A/B` vs `Case A B`), partial batch failure, and a combined inbound+outbound Docker integration test (`//go:build integration`).

#### Requirements for the performer
- Go nested-module setup, Sarama `ClusterAdmin`/`SyncProducer`, and `testcontainers-go/modules/kafka`.

#### Verification
- Inside `queue/kafka/`: `go test -race ./...`, `golangci-lint`, `ifaceguard`, and `go generate ./...` pass.
- Docker-enabled release gate: `go test -race -tags=integration ./...` passes (serializing against any other Docker Kafka test).

#### Exit criteria
- All unit tests pass with `-race`; non-test imports of `queue/kafka` contain zero `gomock` and zero direct `encoding/json` v1.
- Mandatory Docker integration gate passes prior to tagging `queue/kafka/v2.0.0`.

#### Relation
- Depends on `UNT.01C` (`queue/itest.InboundHarness`) and `UNT.01A`.
- Edit-independent of `UNT.02`, `UNT.03`, `UNT.04`; shares Docker daemon with Kafka examples during integration checks (serialize).

#### Risks
- **Local Docker unavailability during unit development:** Impact: LOW. Mitigation: unit tests run without Docker; Docker-enabled integration check is a hard gate in `UNT.06` before tagging `queue/kafka/v2.0.0`.

---

### Unit UNT.06: Multi-Module Verification, Docs, Examples, and Ordered `v2.0.0` Release

#### Goal
Complete final cross-module verification (`GOWORK=off`), documentation and isolated examples migration, consumer dry-run validation, and ordered publication of `v2.0.0`, `grpc/v2.0.0`, and `queue/kafka/v2.0.0`.

#### Behavior
- Every module (`.`, `grpc`, `queue/kafka`, `docs/itestkit/examples`) builds, passes tests, passes `golangci-lint`, and passes `ifaceguard` independently (`GOWORK=off`).
- `README.md`, `docs/itestkit/SKILL.md`, `docs/itestkit/assets/components.md`, and `docs/itestkit/examples/*` accurately document `v2` (and `AGENTS.md` rule 2 is updated to remove the stale assumption that `examples/grpc` fails while clearly separating fast vs Docker-dependent examples).

#### Work
- Update `README.md`, `AGENTS.md`, `docs/itestkit/SKILL.md`, `docs/itestkit/assets/components.md`, and `docs/itestkit/examples/*` (replacing `examples/httpserver` with `examples/httpkit`, adding `examples/sqlcheck`, updating `examples/queue/inbound` and `examples/queue/outbound` to `queue/kafka/v2`, updating `examples/grpc`, `examples/httpmock`, `examples/real`, etc. to `v2`).
- Run `GOWORK=off go mod tidy` on root; verify root `go list -deps ./...` (zero `protobuf`, zero `gomock`), root `go list -m all` (zero `grpc`, `sarama`, `testcontainers-go`, `docker`, `otel`), and direct source scan (zero `encoding/json` v1 in library `.go` files).
- Execute ordered RC dry run (optional `v2.0.0-rc.1` -> adapter RCs -> consumer validation), then final release:
  1. Tag and push `v2.0.0` on root.
  2. Pin `github.com/n-r-w/itestkit/v2 v2.0.0` in `grpc/go.mod` and `queue/kafka/go.mod` (zero `replace` directives), run `go mod tidy`, verify `GOWORK=off` `test` + `lint` + `ifaceguard` (and `-tags=integration` with Docker for `queue/kafka`), commit final manifests, and tag `grpc/v2.0.0` and `queue/kafka/v2.0.0`.
  3. Pin published `v2.0.0` modules in `docs/itestkit/examples/go.mod`, verify compilation (`go test -run '^$' ./...`), fast example execution, and Docker outbound example execution with `GOWORK=off`.
  4. Verify installation and compilation from a fresh external consumer module outside the repository.

#### Requirements for the performer
- Multi-module Go release discipline (`GOWORK=off`, `go.sum` hygiene, proxy propagation handling), Docker-enabled test environment, and technical documentation accuracy.

#### Verification
- Independent final checks split cleanly by area (core, HTTP/SSE, adapters/release) plus full `GOWORK=off` verification across all four modules.
- Fresh external consumer smoke test resolves and compiles `itestkit/v2`, `grpc/v2`, and `queue/kafka/v2`.

#### Exit criteria
- All three released modules and `docs/itestkit/examples` pass `GOWORK=off` tests, `-race`, `golangci-lint`, and `ifaceguard` (including Docker integration tests for `queue/kafka`).
- Root module graph (`GOWORK=off go list -m all`) is free of heavy SDKs; all production packages are free of `protobuf`, `gomock`, and direct `encoding/json` v1 imports.
- Tags `v2.0.0`, `grpc/v2.0.0`, and `queue/kafka/v2.0.0` are published and verified from a clean consumer module.

#### Relation
- Depends on `UNT.01C`, `UNT.02`, `UNT.03`, `UNT.04`, and `UNT.05`.
- Single owner of final `go.mod`/`go.sum` pins, `docs/itestkit/examples/go.mod`, docs, and release tags.

#### Risks
- **Go module proxy indexing delay during root-first tagging:** Impact: MEDIUM. Mitigation: verify with `GOPROXY=direct` when proxy indexing lags, and never tag adapters before root `v2.0.0` is resolvable.

---

### Unit UNT.07: Deferred Follow-Up Delivery — MCP Submodule (`mcp/v2`) and Narrowed Process Helpers (`proc`)

#### Goal
After Delivery A (`v2.0.0`) is shipped and validated on real consumers, deliver `github.com/n-r-w/itestkit/mcp/v2` and a narrowed, consumer-validated `github.com/n-r-w/itestkit/v2/proc` package.

#### Behavior
- **`mcp/v2` (`./mcp/go.mod`):** Multi-client `modelcontextprotocol/go-sdk` session registry, `ListTools` (optional `strip_descriptions`), `ListToolAnnotations`, `ListPrompts`/`GetPrompt`, `CallTool` (pluggable response validator/normalizer hook + `protocol_error`), async `Begin`/`Finish`/`Cancel`, `AwaitProgress`, and raw stdio EOF disconnect probe.
- **`proc` (`github.com/n-r-w/itestkit/v2/proc`):** Narrowed to reusable process-lifecycle primitives validated across harnesses (behind explicit `//go:build unix` constraints where POSIX signals/syscalls apply, with documented OS scope and FIFO close/EOF behavior if FIFO gates are included).

#### Work
- Create `mcp/go.mod` (`module github.com/n-r-w/itestkit/mcp/v2`, `go 1.27`) requiring `github.com/n-r-w/itestkit/v2` (at `v2.0.0` if no `v2.1` core APIs are needed, else `v2.1.0`) and current latest stable `github.com/modelcontextprotocol/go-sdk`.
- Implement `mcp/` and narrowed `proc/` in parallel; assign one integration owner to update `taskfile.yml`, `README.md`, `docs/itestkit/SKILL.md`, `docs/itestkit/assets/components.md`, and `docs/itestkit/examples/` (keeping MCP examples inside `docs/itestkit/examples/go.mod` so root stays free of `modelcontextprotocol/go-sdk`).
- Release `v2.1.0` (if root `proc` is included) and `mcp/v2.0.0` using the same `GOWORK=off` verification gates.

#### Requirements for the performer
- Experience with `github.com/modelcontextprotocol/go-sdk` and Unix process/signal semantics under Go `-race`.

#### Verification
- Inside `mcp/`: `GOWORK=off go test -race ./...`, `golangci-lint`, and `ifaceguard` pass.
- Inside root: `GOWORK=off go test -race ./proc/...`, `go list -m all` confirms zero `modelcontextprotocol/go-sdk` in root.

#### Exit criteria
- All `mcp/v2` and `proc` tests pass with `-race` and zero leaked child processes or file descriptors.
- Root `go.mod` remains free of `modelcontextprotocol/go-sdk`.
- Tags `v2.1.0` and `mcp/v2.0.0` are published and documented.

#### Relation
- Depends on `UNT.06` (`v2.0.0` published).
- `mcp/` and `proc/` edit disjoint directories and can be implemented in parallel before a single integration owner updates tooling, docs, examples, and tags.

#### Risks
- **Scope creep or OS portability gaps in `proc`:** Impact: LOW. Mitigation: gate `proc` API inclusion on demonstrated multi-harness reuse and constrain POSIX-specific code behind `//go:build unix`.

## Test Strategy

- **Unit & component testing (every unit):** `go test -race ./...` per module, `golangci-lint run --config <root>/.golangci.yml`, and `ifaceguard --config <root>/ifaceguard.cfg`.
- **Verification staging:**
  - Early independent behavioral check on fixed `UNT.01B` revision (core runner, `JSONNumber`, failure provenance, expectations, templates, matchers) running in parallel with downstream units (`UNT.02`–`UNT.04`).
  - Final independent checks split across three focused scopes: (1) core + `httpmock`/`sqlcheck`/`queue/itest`, (2) `httpkit` + SSE + `WaitForHTTPState`, and (3) `grpc/v2` + `queue/kafka/v2` + multi-module release/examples isolation.
- **Parallel work resource controls:**
  - Root `go.mod`/`go.sum`, `go.work`, `ifaceguard.cfg`, and `taskfile.yml` have a single owner per stage (`UNT.01A`, then `UNT.06`).
  - During parallel execution (`UNT.02`–`UNT.05`), format only owned directories, serialize `golangci-lint` (or use explicit `--allow-parallel-runners`), and serialize Docker-backed Kafka tests.
- **Cross-module isolation & consumer dry run:** Mandatory `GOWORK=off` checks (`go list -deps ./...`, `go list -m all`, `go test -race ./...`, and `go test -race -tags=integration ./...` for `queue/kafka`) plus dry-run validation across reference consumer patterns (`subfleet`, `gamepult`, `new-calc-price`, `cp-gateway`).

## Release and Rollback

- **Release sequence:**
  1. Optional RC pass: tag `v2.0.0-rc.1` -> pin & verify `grpc/v2.0.0-rc.1` and `queue/kafka/v2.0.0-rc.1` -> consumer dry run.
  2. Final release: tag `v2.0.0` -> pin `itestkit/v2 v2.0.0` in `grpc/go.mod` and `queue/kafka/go.mod` -> run `go mod tidy` + `GOWORK=off` tests/lint/Docker integration -> commit -> tag `grpc/v2.0.0` and `queue/kafka/v2.0.0` -> pin and verify `docs/itestkit/examples/go.mod` -> fresh external consumer smoke test.
  3. Later: release `v2.1.0` and `mcp/v2.0.0`.
- **Rollback:** Consumers not yet migrated remain unaffected on `github.com/n-r-w/itestkit@v1.6.0`. Already-migrated consumers require reverting both module requirements and `v2` source/import changes to return to `v1.6.0`. Broken `v2.0.0` tags are never edited in place; publish a forward fix (`v2.0.1`) with a `retract` directive in `go.mod` if needed.

## Dependencies and Resourcing

- Go 1.27+ toolchain (`encoding/json/v2`, `encoding/json/jsontext`).
- `golangci-lint` v2, pinned `ifaceguard`, `go.uber.org/mock/mockgen`, and `task` CLI.
- Docker daemon for mandatory `queue/kafka` integration verification (`-tags=integration`) and outbound Kafka example check.
- Access to reference consumer suites (`subfleet`, `gamepult`, `new-calc-price`, `cp-gateway`) for pre-release dry-run validation.

## Project Definition of Done

- All released modules (`.`, `grpc`, `queue/kafka`) and `docs/itestkit/examples` pass `GOWORK=off` `go test -race ./...`, `golangci-lint`, and `ifaceguard` (plus `-tags=integration` with Docker for `queue/kafka`).
- Root module `GOWORK=off go list -m all` is free of `google.golang.org/protobuf`, `google.golang.org/grpc`, `IBM/sarama`, `testcontainers-go`, `docker/docker`, `opentelemetry`, and `modelcontextprotocol/go-sdk`; root `GOWORK=off go list -deps ./...` is free of `protobuf` and `gomock`; zero direct `encoding/json` v1 imports remain in library `.go` files across all modules.
- `README.md`, `AGENTS.md`, `docs/itestkit/SKILL.md`, `docs/itestkit/assets/components.md`, and `docs/itestkit/examples/*` are updated to `v2`.
- Published tags (`v2.0.0`, `grpc/v2.0.0`, `queue/kafka/v2.0.0`) resolve and compile from a fresh consumer module.

## Assumptions

- `v1.6.0` consumers do not require automated codemods beyond the migration summary and breaking-changes table; `/v2` module paths allow gradual repo-by-repo migration.
- `httpmock` multi-target dispatch remains additive on top of single-server `HTTPMock()` so single-mock suites require only the `/v2` import update.
- Reference consumer suites (`subfleet`, `gamepult`, `new-calc-price`, `cp-gateway`) provide sufficient breadth across HTTP, SSE, SQL, gRPC, Kafka, and `testcalendar` to validate `v2.0.0` before tagging.

## Open Questions

None. All open design questions have been resolved in [Technical Solution: itestkit v2](technical-solution.md).

## Standards Deviations

- **`ifaceguard.cfg` library-default allowlist:** Because `itestkit` is a reusable library exporting convenience implementations of its own extension ports (`AlwaysOKStatus` for `StatusCodec`/`ErrorInspector`, `NoopLifecycle` for `SuiteLifecycle`, `MapRegistry` for `HandlerRegistry`), those library-default interfaces are explicitly listed under `ignoreinterfaces` in `ifaceguard.cfg`. All harness/transport adapter contracts (`httpkit`, `httpmock`, `sqlcheck`, `queue/itest`) remain strictly consumer-owned without exceptions.

## References

- [Technical Solution: itestkit v2](technical-solution.md) — Full architectural design, module topology, `JSONNumber` and failure-provenance contracts, HTTP/SSE/SQL/gRPC/Kafka specifications, and multi-consumer migration notes.
- [AGENTS.md](../../../AGENTS.md) — Repository verification and documentation rules (`task test`, `task lint`, `task fmt`, `SKILL.md` and `examples/` sync).
- [taskfile.yml](../../../taskfile.yml) — Current single-module task definitions to be extended in `UNT.01A`.
