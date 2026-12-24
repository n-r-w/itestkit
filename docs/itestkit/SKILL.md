---
name: itestkit
description: "Applies when writing, changing, or reviewing itestkit v2 integration tests, including their JSONC fixtures, harnesses, and handlers."
metadata:
  version: "2.0"
---

<itestkit_usage>

Paths in this skill are relative to this skill's directory.

<guidelines>
1. Use Go 1.27+ and `github.com/n-r-w/itestkit/v2`. The loader discovers `*.jsonc` recursively in sorted path order, strips comments, and rejects unknown fixture fields, trailing commas, and trailing data. A source wrapped by `testcalendar` preprocesses comments and trailing commas with `hujson`.
2. Give each case a unique nonblank `name` and nonempty `steps`. `description` and `labels` are optional metadata. Each step needs `id`, `kind`, `handler`, and `request`. Step IDs are unique within the case and cannot contain `.`. Supported kinds: `prepare`, `action`, `publish`, `await`, `verify`, `cleanup`.
3. Put response assertions in `expect` with optional `expect_mode` (`exact` by default or `partial`). `"expect": null` asserts JSON null; omitting `expect` makes no response check. `expect_mode` is invalid without `expect`. Alternatively, use `expect_error` with a non-success `code` parsed by the load-time codec and an optional `message_contains` substring. The two forms are mutually exclusive and neither is allowed on `cleanup`. Matching `expect_error` consumes the invocation error, produces no output, and permits later steps to run.
4. Only raw invocation errors can satisfy an error expectation. A top-level non-success `assert.code` matches only an unconsumed raw invocation error and may use `message_contains`. Framework/input failures, expectation mismatches, retry exhaustion, and cleanup failures are fatal independently of expected status. After failure, remaining non-cleanup steps stop; cleanup still runs in declared order.
5. For `await` use fixture `retry` or a loader default via `WithDefaultAwaitRetry`. A fixture block replaces the default; supply positive `timeout_ms` and `interval_ms` and optionally positive `max_attempts`. Without a cap, the timeout bounds attempts. Response expectations retry invocation errors and mismatches; error expectations retry success or a mismatched invocation error. Invalid templates, decoding, normalization, or invalid matcher definitions are not retryable. Only expectation-free awaits can make a final probe after the deadline if the parent is still active and the attempt budget allows it.
6. Omit top-level `assert` if at least one step has an expectation; the case then expects successful completion. Explicit `null` and `{}` are invalid. If `assert` is present, give it `code`. A success assertion without `response` requires a step expectation and forbids `response_mode`, `response_from_step`, and `message_contains`. With `response`, select a target via `response_from_step` or use the last output-producing `action`; an `expect_error` step cannot be the target. An explicit `"response": null` asserts JSON null.
7. For both `expect` and `assert.response`, `exact` checks complete responses. Static exact expectations without matchers go through the handler decoder at load time; templated exact expectations resolve at runtime, and matchers are materialized against actual JSON before handler decoding and normalization. `partial` compares against the canonical JSON projection without handler decoding; object keys form a recursive subset. In both modes arrays are ordered with equal length unless a matcher changes that rule, and number equality is lexical.
8. Use `{{steps.<id>.response}}` or `{{steps.<id>.response.<path>}}` in string values of requests, step response expectations, and `assert.response`. Paths traverse fields and zero-based array indices. A single token (with optional surrounding whitespace) preserves the JSON type; inline or adjacent tokens accept only strings, numbers, and booleans. Missing outputs or paths and malformed tokens fail; unrelated braces remain literal. Escape the prefix as `\{\{steps.` in decoded text (`\\{\\{steps.` in a JSONC string). Substituted data is not re-scanned as templates or interpreted as matcher syntax. Fixture-authored matcher arguments can interpolate; regex text is not automatically escaped.
9. Successful outputs are snapshotted as `Invoke → NormalizeResponse → NormalizeJSONValue`. Templates, comparisons, and response dumps use the canonical JSON projection. Preserve any fields that templates consume and put derived values in sibling fields. For an exact expectation against a derived JSON view that cannot round-trip through the protocol decoder, use `DecodeExpectedJSON` for `DecodeExpectedResponse` (the `JSONHandler` default).
</guidelines>

<matchers>
Matchers are fixture-authored single-key objects. Other dollar-prefixed objects are literal JSON. These are the supported matchers in both modes unless noted:

- `$present: true`: an object field exists, even if its value is null.
- `$absent: true`: an object field is missing; partial mode only.
- `$not_empty: true`: a string, array, or object is nonempty; whitespace counts.
- `$matches: "pattern"`: a string matches a Go regular expression.
- `$rfc3339: true`: a string is an RFC3339 timestamp.
- `$same_instant: "timestamp"`: an RFC3339 string represents the same instant.
- `$contains: "text"`: a string contains a literal substring.
- `$not_contains`: a string contains none of the specified literal substrings. Supply a string or a nonempty array of strings.
- `$unordered: [...]`: an array has the same length and every expected item matches a distinct actual item in any order.
- `$contains_items: [...]`: like `$unordered`, but extra actual items are allowed.
- `$json`: a string holds one valid JSON value that matches the argument recursively in the active mode.
</matchers>

<requirements>
1. Embed cases with `embed.FS` and load them with `LoadCases` so test binaries can find their fixtures.
2. Drive setup, calls, and response checks from JSONC. Put expected values on the step that produces them or in `assert.response`, not in both. Prefer exact full API responses; use partial assertions only when the project allows them and the selected fields prove the scenario. Match dynamic fields by the strongest applicable invariant in <matchers>.
3. Follow the consuming project's layout. Group fixtures by feature, organize Go suite code by responsibility, and comment the case scenario and non-obvious steps.
4. For calendar macros, wrap the source with `testcalendar.New().WrapSource(source)` before loading it. When the system under test uses its own clock, inject `testcalendar.FixedNow()` there too. See <testcalendar> in `assets/components.md`.
5. Follow the consuming project's convention for isolating Docker-dependent tests, such as a separate `integration` build tag.
6. Use `ITESTKIT_RESPONSE_DUMP` to inspect normalized structure, not to derive expected values. Calculate assertions independently from requirements and invariants.
</requirements>

<fixtures>
Minimal JSONC case:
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
</fixtures>

<minimal_example>
Use `SuiteCaseHarnessFactory[SC, C]` for case-local resources and `SuiteLifecycle[SC]` for shared resources. Use `NoopLifecycle()` (a `SuiteLifecycle[struct{}]`) when only the case harness needs setup. See [the custom example](examples/custom) or [the gRPC example](examples/grpc) for complete wiring.

```go
cases, err := itestkit.LoadCases(source, "cases", registry)
if err != nil {
    t.Fatal(err)
}
itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), caseFactory)
```

- `LoadCases[C]` returns `([]Case[C], error)`. For multiple roots, use `LoadCasesFromSources(registry, sources, opts...)` with `[]SourceRoot` (fields `Name`, `Source`, `RootDir`). The source order is preserved; paths sort within each source. Empty sources are allowed but the union must contain a case, and case names must be unique across the union.
- Load options: `WithStatusCodec(codec)` controls fixture status parsing and the stored `Case.SuccessCode`. `WithDefaultAwaitRetry(itestkit.AwaitRetry{TimeoutMS: 3000, IntervalMS: 20})` sets a default, with zero `MaxAttempts` meaning no attempt cap. Run option `WithErrorInspector(inspector)` classifies errors with `FromError(error) (code, message string, ok bool)`. The default for both contracts is `AlwaysOKStatus()`, which accepts `OK` and recognizes no errors.
- `WithCaseSkip(func(itestkit.CaseInfo) (bool, string))` skips before case-harness creation. `CaseInfo` exposes `Name`, `SourcePath`, `Description`, and `Labels`. Filter loaded cases before `RunCases` if you need to avoid suite setup.
- Prefer `JSONHandler(fn)` for `func(context.Context, C, Req) (Resp, error)` or `BindComponent(extract, fn)` for `extract func(C) Sub` and `fn func(Sub, context.Context, Req) (Resp, error)`. Put static handlers in `NewMapRegistry(map[string]itestkit.Handler[C]{...})` and combine registries via `ComposeRegistries`, which rejects duplicate names. A handler can implement `StepKindValidator.ValidateStepKind(itestkit.StepKind) error`.
- Use `encoding/json/jsontext.Value` for raw JSON. `DecodeStrictJSON(raw, target)` rejects unknown members and trailing data. `DecodeExpectedJSON(raw)` and `NormalizeJSONValue(value)` produce canonical trees with `JSONNumber` values instead of lossy float conversions. Use `ValidateExpectedJSON(expected, mode)` to validate matcher definitions and `MatchExpectedJSON(expected, actual, mode)` to compare using `MatchModeExact` or `MatchModePartial`.
- Run options include `WithContinueOnFailure()`, `WithParallelCases()`, `WithParallelismLimit(n)`, and `WithParallelismLimiter(limiter)`. For concurrent runs, share one `NewParallelismLimiter(n)`; it takes precedence over a per-run limit. Fail-fast cancellation affects only the failing run.
- `ITESTKIT_RESPONSE_DUMP="case name"` selects one case, disables parallel execution, and substitutes a dump for the top-level response comparison, not for step expectations or status checks. It reports the normalized response between dump markers. If `response_from_step` is set, that output must exist. Otherwise it selects the last output-producing action, falling back to the last output-producing non-cleanup step. Without a qualifying output it reports an error.
</minimal_example>

<component_guides>
Read `assets/components.md` for required preset fixture fields and normalized response shapes when wiring external calls, inbound HTTP/SSE, outbound HTTP mocks, SQL, broker-neutral queues, Kafka, gRPC, or calendar macros.
</component_guides>

<examples>
Before planning to use `itestkit`, read the examples closest to your case:
1. [Simple gRPC client](examples/grpc)
2. [Custom itestkit implementation](examples/custom)
3. [Inbound queue publishing](examples/queue/inbound)
4. [Kafka outbound producer preset (Docker)](examples/queue/outbound)
5. [Outbound HTTP mock](examples/httpmock)
6. [Synchronous external API call](examples/extapisync)
7. [Calendar macros and fixed application clock](examples/bookingcalendar)
8. [Asynchronous external API call](examples/extapiasync)
9. [Synchronous external gRPC API call](examples/extapigrpcsync)
10. [Service with gRPC, external APIs, and a database](examples/real)
11. [Adapter-style external gRPC call (target and dial options)](examples/extapigrpcadapter)
12. [Inbound HTTP handler](examples/httpkit)
13. [SQL execution and query assertions](examples/sqlcheck)
14. [Kafka inbound topic provisioning and publishing (Docker)](examples/queue/inbound/kafka)
</examples>

</itestkit_usage>
