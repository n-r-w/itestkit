<go_api>

Paths in this reference are relative to the `itestkit` skill directory.

<minimal_wiring>
Use `SuiteCaseHarnessFactory[SC, C]` for per-case resources and `SuiteLifecycle[SC]` for shared suite resources; pass `NoopLifecycle()` (`SuiteLifecycle[struct{}]`) when only per-case setup is needed. See `examples/custom` or `examples/grpc` for full wiring.

```go
cases, err := itestkit.LoadCases(source, "cases", registry)
if err != nil {
	t.Fatal(err)
}
itestkit.RunCases(t, cases, itestkit.NoopLifecycle(), caseFactory)
```
</minimal_wiring>

<loading>
1. `LoadCases[C](source, rootDir, registry, opts...)` loads a single `CaseSource` and returns `([]Case[C], error)`.
2. `LoadCasesFromSources[C](registry, sources, opts...)` loads multiple `[]SourceRoot` entries (`Name`, `Source`, `RootDir`), preserving source order and sorting paths within each source; empty sources are allowed, the combined union must contain at least one case, and case names must be unique across the union.
3. `WithStatusCodec(codec)` configures fixture status parsing and records `Case.SuccessCode` at load time; omitting it defaults to `AlwaysOKStatus()` (accepts `"OK"`).
4. `WithDefaultAwaitRetry(itestkit.AwaitRetry{TimeoutMS: 3000, IntervalMS: 20})` sets the default retry policy for `await` steps; zero `MaxAttempts` means no attempt cap.
</loading>

<running>
1. `WithErrorInspector(inspector)` classifies raw invocation errors via `FromError(error) (code, message string, ok bool)`; omitting it defaults to `AlwaysOKStatus()` (recognizes no errors).
2. `WithCaseSkip(func(itestkit.CaseInfo) (bool, string))` skips matching cases before creating the case harness (`CaseInfo` exposes `Name`, `SourcePath`, `Description`, and `Labels`); filter `[]Case[C]` before `RunCases` to skip suite setup as well.
3. Parallelism and failure control options are `WithContinueOnFailure()`, `WithParallelCases()`, `WithParallelismLimit(n)`, and `WithParallelismLimiter(limiter)`:
   1) Runs are sequential unless enabled for parallel execution. Use `WithParallelCases()` for 10 slots per run or `WithParallelismLimit(n)` for a positive local limit.
   2) Pass the same `NewParallelismLimiter(n)` via `WithParallelismLimiter` to enable parallel execution with one combined limit across runs. A non-nil shared limiter overrides the local limit in either option order.
   3) Explicit `go test -parallel N` caps the selected limit at N without enabling parallel cases. Omit it to keep the configured limit. In `examples/custom`, `-p 2 -parallel 2` allows two active cases out of eight slots; `-p` controls package concurrency separately.
   4) Fail-fast cancellation stops only the failing `RunCases` invocation. Use `WithContinueOnFailure()` to run all eligible cases under the same limit.
4. `ITESTKIT_RESPONSE_DUMP="case name"` selects one case, disables parallel execution, and replaces top-level response comparison (not step expectations or status checks) with a normalized dump between dump markers:
   1) When `response_from_step` is set, that step's output must exist.
   2) Otherwise it selects the last output-producing `action`, falling back to the last output-producing non-cleanup step, and fails if no qualifying output exists.
</running>

<handlers_and_json>
1. Wrap typed Go functions with `JSONHandler(fn)` for `func(context.Context, C, Req) (Resp, error)` or `BindComponent(extract, fn)` for `extract func(C) Sub` and `fn func(Sub, context.Context, Req) (Resp, error)`.
2. Register static handlers in `NewMapRegistry(map[string]itestkit.Handler[C]{...})` and combine registries with `ComposeRegistries`, which rejects duplicate names across registries.
3. Implement optional `StepKindValidator.ValidateStepKind(itestkit.StepKind) error` on a handler to reject disallowed step kinds at load time and before runtime dispatch.
4. Use `encoding/json/jsontext.Value` for raw JSON contracts and core JSON helpers for lossless handling:
   1) `DecodeStrictJSON(raw, target)` rejects unknown fields and trailing data while preserving `JSONNumber` inside untyped `any` slots.
   2) `DecodeExpectedJSON(raw)` and `NormalizeJSONValue(value)` build canonical JSON trees with `JSONNumber` tokens instead of lossy `float64` conversions.
   3) `ValidateExpectedJSON(expected, mode)` validates matcher syntax and placement without running a comparison.
   4) `MatchExpectedJSON(expected, actual, mode)` compares canonical values using `MatchModeExact` or `MatchModePartial`.
</handlers_and_json>

</go_api>
