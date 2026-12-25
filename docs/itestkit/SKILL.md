---
name: itestkit
description: "Applies when writing, changing, or reviewing Go JSONC integration tests using github.com/n-r-w/itestkit/v2, including fixtures, harnesses, and handlers."
metadata:
  version: "2.0"
---

<itestkit_usage>

Paths in this skill are relative to this skill's directory.

<fixture_rules>
1. Target Go 1.27+ and `github.com/n-r-w/itestkit/v2`.
2. Fixture loading discovers `*.jsonc` recursively in sorted path order, strips comments, and rejects unknown fields, trailing commas, and trailing data; wrapping a source with `testcalendar` preprocesses comments and trailing commas via `hujson`.
3. Every case requires a unique nonblank `name` and nonempty `steps`; `description` and `labels` are optional metadata.
4. Every step requires `id`, `kind`, `handler`, and `request`:
   1) Step IDs are unique within a case and cannot contain `.`.
   2) Supported step kinds are `prepare`, `action`, `publish`, `await`, `verify`, and `cleanup`.
5. Step expectations use either `expect` or `expect_error`, never both, and neither is allowed on `cleanup`:
   1) `expect` checks the step's normalized response using optional `expect_mode` (`exact` by default, or `partial`); `"expect": null` asserts JSON null, omitting `expect` skips response checking, and `expect_mode` without `expect` is invalid.
   2) `expect_error` requires a non-success `code` accepted by the load-time status codec and supports optional `message_contains`; a matching error consumes the raw invocation error, produces no step output, and allows later steps to run.
6. Error provenance separates service errors from framework and harness failures:
   1) Only raw handler invocation errors can satisfy `expect_error` or a top-level non-success `assert.code` (which matches only an unconsumed invocation error and supports optional `message_contains`).
   2) Fixture decode failures, invalid templates, invalid matchers, expectation mismatches, retry exhaustion, and cleanup failures are fatal regardless of expected status.
   3) After any fatal step failure, remaining non-cleanup steps stop while `cleanup` steps still run in declared order.
7. `await` steps require either a fixture `retry` object or a loader default set with `WithDefaultAwaitRetry`:
   1) A fixture `retry` object replaces the loader default; supply positive `timeout_ms` and `interval_ms`, plus optional positive `max_attempts` (omitting it lets the timeout bound attempts).
   2) `await` with `expect` retries invocation errors and response mismatches; `await` with `expect_error` retries success and mismatched invocation errors.
   3) Invalid templates, request decoding failures, normalization errors, and invalid matcher definitions fail immediately without retrying.
   4) Only expectation-free `await` steps may execute a final probe after the deadline when the parent context is still active and attempt budget remains.
8. Top-level `assert` controls case-level status and final response checks:
   1) Omit `assert` when at least one step defines an expectation; the case then expects successful completion.
   2) Explicit `"assert": null` and `"assert": {}` are invalid; whenever `assert` is present, `code` is required.
   3) A success `assert` without `response` requires at least one step expectation and forbids `response_mode`, `response_from_step`, and `message_contains`.
   4) When `assert.response` is present, target a specific step via `response_from_step` or default to the last output-producing `action` (an `expect_error` step cannot be targeted); `"response": null` asserts JSON null.
9. Response comparison uses canonical JSON projection and lexical number equality (`1 != 1.0`):
   1) In `exact` mode, static expectations without matchers decode through the handler's `DecodeExpectedResponse` at load time; templated expectations resolve at runtime, and matchers materialize against actual JSON before handler decoding and normalization.
   2) In `partial` mode, comparison runs directly against the canonical JSON projection without handler decoding, treating object keys as a recursive subset.
   3) In both modes, arrays require equal length in order unless a matcher overrides array matching.
10. Output snapshots and template interpolation share the normalized projection (`Invoke` -> `NormalizeResponse` -> `NormalizeJSONValue`):
    1) Reference prior outputs in string values of `request`, `step.expect`, and `assert.response` using `{{steps.<id>.response}}` or `{{steps.<id>.response.<path>}}` (field names and zero-based array indices).
    2) A standalone token (allowing surrounding whitespace) preserves its JSON type; inline or adjacent tokens accept only strings, numbers, and booleans.
    3) Missing outputs, missing paths, and malformed tokens fail; unrelated braces stay literal; escape the prefix as `\{\{steps.` in decoded text (`\\{\\{steps.` in JSONC).
    4) Substituted values are not re-scanned as templates or parsed as matcher syntax; fixture-authored matcher arguments may interpolate values (regex text is not auto-escaped).
    5) Keep fields consumed by downstream templates intact when normalizing responses and place derived fields beside them; use `DecodeExpectedJSON` for `DecodeExpectedResponse` (the `JSONHandler` default) when an exact expectation compares a derived view that cannot round-trip through a protocol decoder.
</fixture_rules>

<matchers>
Matchers are fixture-authored single-key objects; all other `$`-prefixed objects are treated as literal JSON. Supported matchers (valid in both `exact` and `partial` modes unless noted):

- `$present: true`: an object field exists, even when its value is `null`.
- `$absent: true`: an object field is absent (`partial` mode only).
- `$not_empty: true`: a string, array, or object is nonempty (whitespace counts as nonempty).
- `$matches: "pattern"`: a string matches a Go regular expression.
- `$rfc3339: true`: a string is a valid RFC3339 timestamp.
- `$same_instant: "timestamp"`: an RFC3339 string represents the same instant.
- `$contains: "text"`: a string contains the exact literal substring.
- `$not_contains`: a string contains none of the specified literal substrings (accepts a string or a nonempty string array).
- `$unordered: [...]`: an array has identical length and every expected item matches a distinct actual item in any order.
- `$contains_items: [...]`: an array contains distinct items matching every expected item in any order (extra actual items allowed).
- `$json`: a string contains one valid JSON value matching the argument recursively in the active mode.
</matchers>

<authoring_rules>
1. Embed fixtures with `embed.FS` and load them with `LoadCases` (or `LoadCasesFromSources` for multiple roots) unless the consuming repository uses another fixture-source convention such as generated `fstest.MapFS` cases.
2. Drive setup, operations, and assertions from JSONC, placing response expectations either on the producing step or in `assert.response`, not both.
3. Prefer exact full-response assertions; use `partial` mode when the repository permits it and the selected fields verify the scenario, matching dynamic values with the strongest invariant in `<matchers>`.
4. Match the consuming repository's suite layout, group fixtures by feature, organize Go harness code by responsibility, and comment the case scenario and non-obvious steps.
5. Wrap the case source with `testcalendar.New().WrapSource(source)` for calendar macros and inject `testcalendar.FixedNow()` into any system clock under test.
6. Isolate Docker-dependent integration suites using the consuming repository's convention (for example, an `integration` build tag).
7. Use `ITESTKIT_RESPONSE_DUMP` only to inspect normalized response structure; derive expected values independently from requirements and invariants (see `assets/go-api.md` for dump selection rules).
</authoring_rules>

<minimal_fixture>
```jsonc
{
  "name": "health check ok",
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
</minimal_fixture>

<references>
Load supporting references and examples on demand when wiring Go code or specific presets:

- Go loader, runner (including `go test -parallel` and shared case limits), handler, JSON helper, and `ITESTKIT_RESPONSE_DUMP` reference: `assets/go-api.md`.
- Preset contracts for external APIs, `httpkit` (HTTP/SSE/wait), `httpmock`, `sqlcheck`, `queue/itest`, `queue/kafka/v2`, `grpc/v2`, and `testcalendar`: `assets/components.md`.
- Working examples by scenario:
  1) Simple gRPC client: `examples/grpc`.
  2) Custom handlers, matchers, templates, and a CI case limit: `examples/custom`.
  3) Inbound HTTP and live wire capture: `examples/httpkit`.
  4) Outbound HTTP mocks (single and multi-target): `examples/httpmock`.
  5) SQL execution and query assertions: `examples/sqlcheck`.
  6) Broker-neutral inbound queue (in-memory): `examples/queue/inbound`.
  7) Kafka inbound topic provisioning and publishing (Docker): `examples/queue/inbound/kafka`.
  8) Kafka outbound producer verification (Docker): `examples/queue/outbound`.
  9) Calendar macros and fixed application clock: `examples/bookingcalendar`.
  10) Synchronous external API call: `examples/extapisync`.
  11) Asynchronous external API call: `examples/extapiasync`.
  12) Synchronous external gRPC API call: `examples/extapigrpcsync`.
  13) Adapter-style external gRPC call (target and dial options): `examples/extapigrpcadapter`.
  14) Multi-layer service with gRPC, external APIs, and persistence: `examples/real`.
</references>

</itestkit_usage>
