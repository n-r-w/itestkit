---
name: itestkit
description: "Applies when writing, changing, or reviewing github.com/n-r-w/itestkit integration tests, JSONC cases, harness code, or handlers."
metadata:
  version: "1.6"
---

<itestkit_usage>

Paths in this skill are relative to this skill's directory.

<guidelines>
1. Unified case shape:
  1) top-level `steps[]`: full execution pipeline (ordered)
  2) top-level `assert`: expected outcome
2. JSONC + strict JSON:
  1) comments are stripped
  2) unknown fields are rejected
  3) trailing JSON is rejected
3. Required fields:
  1) case `name`: TrimSpace()'d, unique
  2) `steps`: non-empty
  3) each step: `id`, `kind`, `handler`, `request`
  4) `assert.code`: parsed by `StatusCodec.Parse`
4. Allowed step kinds (full list):
  1) `prepare`
  2) `action`
  3) `publish`
  4) `await`
  5) `verify`
  6) `cleanup`
5. Await retry semantics:
  1) `retry` is allowed only for `kind=await`
  2) `retry` is required for `kind=await`
  3) all retry fields must be positive: `timeout_ms`, `interval_ms`, `max_attempts`
6. Assert semantics:
  1) `code == Success()`:
      - case execution must finish without unexpected error
      - `assert.response` is required
      - response comparison target:
        - `assert.response_from_step` when set
        - otherwise output of the last `action` step
      - `assert.response_mode` values:
        - absent or `exact`: compare full normalized expected and actual responses. Use `{ "$present": true }` as an object field value to assert that the field exists with any value. The marker is not valid at the root or as an array element. A present field with `null` passes.
        - `partial`: compare only fields present in `assert.response`
      - Semantic matcher objects are opt-in expected values in both modes:
        * `{ "$same_instant": "2026-05-30T10:00:00Z" }`: actual and expected values must be RFC3339 strings that represent the same instant.
        * `{ "$rfc3339": true }`: actual value must be an RFC3339 date-time string. Use it when only the format matters and the instant is dynamic.
        * `{ "$matches": "^trace-\\d+$" }`: actual value must be a string that matches the regular expression.
        * `{ "$not_empty": true }`: actual value must be a non-empty string, array, or object. `"   "` passes; `""`, `[]`, `{}`, `null`, numbers, and booleans fail.
      - In `partial` mode:
        * object fields are recursive subsets, arrays require exact length and order, and scalar values use strict equality unless a semantic matcher object is used.
        * use `{ "$present": true }` with the same placement rules as in `exact`.
        * use `{ "$absent": true }` as an object field value to assert that the field is absent from the normalized actual response. A present field, including `null`, fails.
        * expected response stays as raw JSON after source preprocessing and is not decoded through `DecodeExpectedResponse`.
      - Actual response is normalized through `NormalizeResponse`.
  2) `code != Success()`:
      - case must return an execution error
      - `ErrorInspector.FromError` must extract `(code, message)`
      - `assert.response` is ignored
      - `message_contains` is optional substring check for error message
7. Runner behavior details:
  1) non-cleanup steps stop after first unrecoverable failure
  2) cleanup steps still run in declared order after failure
  3) step outputs are stored internally by `step.id`
8. Discovery: `*.jsonc` files are found recursively under rootDir and sorted; `LoadCases` fails if none found.
9. Runtime request templates:
  1) Supported template forms in `steps[].request`:
      - `{{steps.<step-id>.response}}`
      - `{{steps.<step-id>.response.<path>}}`
  2) Template resolution happens during case execution, using outputs of already completed steps.
  3) If template references an unavailable step output or invalid path, case execution fails on that step.
</guidelines>

<requirements>
1. Use `embed` and `itestkit.LoadCases` to embed JSONC case files in the test binary for reliable access across environments.
2. By default, assert full API response bodies in JSONC `assert.response` rather than only status codes or summaries, and do not hardcode expected responses in Go test code. Use `assert.response_mode: "partial"` only when the project explicitly allows partial assertions and the selected fields prove the scenario behavior. In a full response, list every field; for any field whose exact value is not fixed by the scenario (for example, error-wrapper chains, generated SQL, generated IDs, or current timestamps), use a suitable matcher from `<guidelines>` (for example, `$matches` for scenario-defined parts such as entity, failed step, or cause; `$not_empty`; `$rfc3339`; `$same_instant`; or `$present`).
3. Keep test data, API calls, and response assertions driven by JSONC fixtures rather than Go test code so coverage can expand without code changes:
  1) Do not hardcode data seeding in Go code instead of a `prepare` step with a JSONC request.
  2) Do not hardcode API calls in Go code instead of an `action` step with a JSONC request.
  3) Do not hardcode response checks in Go code instead of `assert.response` in JSONC. A handler that compares its step's response against an expectation from its JSONC request (using `itestkit.MatchExpectedJSON` in `<minimal_example>`) is allowed for a step that `assert.response` does not check; if the same expectation appears in both the step request and `assert.response`, keep it only in `assert.response`.
4. Suite layout and fixture comments (follow existing repository layout where established):
  1) Group JSONC cases into subdirectories by feature under test (for example, API handler, queue, or workflow).
  2) Split Go suite code by responsibility (for example, suite lifecycle, case harness factory, handlers, and custom assertions), and separate independent test suites into their own packages or directories.
  3) Comment JSONC cases to state the scenario and each non-obvious step's purpose.
5. If cases use calendar macros (`<test_date...>`, `<test_timestamp...>`, or `<test_rfc3339_timestamp...>`), wrap `CaseSource` with `testcalendar.New().WrapSource(...)` before `itestkit.LoadCases(...)`. If the SUT computes time-dependent fields from its own clock, pass `testcalendar.FixedNow()` to that clock too because `WrapSource(...)` preprocesses fixtures only. Read `<testcalendar>` in `assets/components.md` for macro syntax, formats, and timezone rules.
6. If integration tests require Docker, add a build tag (for example, `//go:build integration`) to all Go files in those test directories, matching repository convention.
7. Use `ITESTKIT_RESPONSE_DUMP` only to inspect the normalized response structure; calculate expected response values independently from requirements, formulas, and invariants.
</requirements>

<fixtures>
Minimal JSONC case:
```jsonc
{
  "name": "health check ok",
  "steps": [
    { "id": "prepare-1", "kind": "prepare", "handler": "Noop", "request": {} },
    { "id": "action-1", "kind": "action", "handler": "Check", "request": { "service": "" } }
  ],
  "assert": {
    "code": "OK",
    "response_from_step": "action-1",
    "response": { "status": "SERVING" }
  }
}
```
</fixtures>

<minimal_example>
1. If your suite does not need shared heavy setup, use a no-op suite context (for example, `struct{}`) and create per-case harnesses in `NewCaseHarness`.
2. For SQL DBs or MongoDB in tests, prefer `github.com/n-r-w/testdock/v2`.
3. For other external integrations (for example, brokers, queues, caches, or third-party services), prefer `https://github.com/testcontainers/testcontainers-go` and its modules.
4. If your handler registry is a simple static map without custom resolve logic, prefer `itestkit.NewMapRegistry(...)` to avoid boilerplate.
5. For strict decode of non-proto `request` and `assert.response`, prefer `itestkit.DecodeStrictJSON(...)` instead of duplicating local helpers.
6. For marker-aware JSON expectations inside custom handlers, decode raw expectation JSON with `itestkit.DecodeExpectedJSON(...)` and compare it with JSON-safe actual data through `itestkit.MatchExpectedJSON(expected, actual, itestkit.MatchModeExact)` or `itestkit.MatchModePartial`.
7. Optional execution options:
  1) `itestkit.WithContinueOnFailure()`
  2) `itestkit.WithParallelCases()`
  3) `itestkit.WithParallelismLimit(n)`
  4) `itestkit.WithParallelismLimiter(limiter)`: pass the same `itestkit.NewParallelismLimiter(n)` to concurrent `RunCases` calls to cap their combined case concurrency. The shared cap takes precedence over `WithParallelismLimit`. Fail-fast cancellation affects only the failing `RunCases` call.
  5) env `ITESTKIT_RESPONSE_DUMP="case name"` runs one case by `Case.Name`, disables parallel execution, and always prints the normalized actual response JSON between dump markers without comparing it with `assert.response`. Command to extract dumped response:
    ```bash
    (ITESTKIT_RESPONSE_DUMP="case name from jsonc" go test ... || true) 2>&1 \
      | awk '/^[[:space:]]*ITESTKIT_RESPONSE_DUMP_BEGIN[[:space:]]*$/{dump=1; found=1; next} /^[[:space:]]*ITESTKIT_RESPONSE_DUMP_END[[:space:]]*$/{dump=0; next} dump {sub(/^        /, ""); print} END {if (!found) exit 2}' \
      | jq . \
      > /tmp/actual-response.json
    ```

Minimal load and run with suite lifecycle:
```go
// 1) Provide integrations:
//   - itestkit.CaseSource (fs.ReadDirFS + fs.ReadFileFS)
//   - itestkit.HandlerRegistry[C]
//   - itestkit.SuiteLifecycle[SC]
//   - itestkit.SuiteCaseHarnessFactory[SC, C]
//   - itestkit.StatusCodec[S] + itestkit.ErrorInspector[S]
// 2) Optional if fixtures use calendar macros:
//   source = testcalendar.New().WrapSource(source)
// 3) Load + run cases:
cases, err := itestkit.LoadCases(source, "cases", registry, statusCodec)
require.NoError(t, err)
itestkit.RunCases(t, cases, lifecycle, caseFactory, errorInspector, statusCodec)
```
</minimal_example>

<component_guides>
Read `assets/components.md` on demand when configuring external API testing (`<ext_api>`), inbound HTTP handlers (`<httpserver>`), outbound HTTP mocks (`<httpmock>`), Kafka (`<kafka>`), gRPC (`<grpc>`), or relative date macros (`<testcalendar>`).
</component_guides>

<examples>
Before planning to use `itestkit`, read the examples closest to your case; each shows working harness, registry, and case files:
1. [Simple gRPC client](examples/grpc)
2. [Custom itestkit implementation](examples/custom)
3. [In-memory queue consumer and DB simulation](examples/queue/inbound)
4. [Kafka outbound producer preset](examples/queue/outbound)
5. [Outbound HTTP mock](examples/httpmock)
6. [Synchronous external API call](examples/extapisync)
7. [Calendar macros + now-provider in SUT](examples/bookingcalendar)
8. [Asynchronous external API call](examples/extapiasync)
9. [Synchronous external gRPC API call](examples/extapigrpcsync)
10. [Complex project with gRPC API, external API call, database, and itests](examples/real)
11. [Adapter-style external gRPC call (target + dial options)](examples/extapigrpcadapter)
12. [Inbound HTTP handler](examples/httpserver)
</examples>

</itestkit_usage>
