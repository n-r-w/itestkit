<ext_api>
How to test external API calls:
1. Keep external API behavior in service-specific handlers and case harness state; do not add transport-specific logic to itestkit core.
2. Use `kind=prepare` to:
  1) seed DB/state
  2) configure external request expectation
  3) configure external stub response
3. Use `kind=action` to call your API/use-case that triggers outbound call.
4. Use `kind=verify` to check external side effects:
  1) call happened
  2) request payload matched
  3) call count is expected
5. For eventual consistency use `kind=await` (with retry) before final verify/read step.
6. Set explicit `assert.response_from_step` for deterministic assert target.
</ext_api>

<httpserver>
How to test inbound HTTP API handlers:
1. Use `github.com/n-r-w/itestkit/httpserver` when JSONC cases must call an in-process `net/http.Handler`.
2. Create a per-case harness that exposes `HTTPHandler() http.Handler`.
3. Use `httpserver.NewRegistry(...)` for the preset `CallHTTP` handler, or `httpserver.NewCallHandler(...)` for manual registration.
4. Fixture request fields:
  1) `method`, `path`, `query`, `headers`, `body`, `raw_body`
  2) `response_body`
  3) `use_cookies`
  4) `csrf.cookie`, `csrf.header`
  5) `capture_headers`, `capture_cookies`
5. Set only one of `body` and `raw_body`.
6. If cases need cookie reuse across steps, create `httpserver.NewCookieJar()` per case and expose `HTTPCookieJar() *httpserver.CookieJar` from the harness. Do not share one jar between cases.
7. Use `csrf` only for valid CSRF flows where a stored cookie must become a request header. `CallHTTP` fails if the cookie is missing or the same header is already set manually.
8. Keep missing and mismatch CSRF cases explicit with `headers`, `use_cookies`, or neither. Do not use `csrf` for those negative cases.
9. JSON response bodies are decoded to JSON-safe values. Non-JSON response bodies are normalized as trimmed strings.
10. Use `httpserver.WithBodyNormalizer(...)` when binary or project-specific bodies must become JSON-safe summaries. Put normalizer settings in `response_body`; return `handled=false` to use the default JSON/string normalization.
11. Requested absent headers in `capture_headers` are normalized as empty arrays, not `null`.
12. Use `httpserver.WithBaseURL(...)` when the handler uses request host.
13. For success checks, set `assert.response_from_step` to the `CallHTTP` step when it is not the last action step.
</httpserver>

<httpmock>
How to test outbound HTTP calls:
1. Use `github.com/n-r-w/itestkit/httpmock`: call `httpmock.NewServer(t)` when the SUT needs an outbound HTTP base URL, or for in-process requests use `httpmock.NewHandler()` for planned responses or `httpmock.NewPassThroughHandler(handler)` to delegate matched requests. Both handler constructors avoid a listener and return an empty `URL()`.
2. Create the mock in the per-case harness and expose `HTTPMock() *httpmock.Server`.
3. Use preset handlers: `PlanHTTPCalls`, `AwaitHTTPCalls`, `VerifyHTTPCalls`.
4. Fixture fields:
  1) request: `method`, `path`, `query`, `query_mode`, `headers`, `headers_mode`, `headers_present`, `body`, `body_subset`, `raw_body`, `expected_count`
  2) response: `response.status`, `response.headers`, `response.body`, `response.raw_body`
  3) order: `ordering`
5. Allowed modes:
  1) `query_mode`: `exact`, `subset`; empty means `exact`
  2) `headers_mode`: `exact`, `subset`; empty means `exact`
  3) `ordering`: `strict`, `any`; empty means `any`
6. Set only one of `body`, `body_subset`, and `raw_body` per expected request.
7. Use `body_subset` for JSON subset matching and `raw_body` for exact string matching.
8. Use `headers_present` for dynamic headers whose values must not be compared but whose absence must fail matching.
9. For success checks, set `assert.response_from_step` to the action or verify step that owns the expected response.
10. Use `calls: []` to assert that the SUT makes no outbound HTTP requests. Any observed request receives HTTP 500 and makes `VerifyHTTPCalls` fail with an unexpected-request error in both `strict` and `any` ordering modes.
</httpmock>

<kafka>
How to test Kafka interactions:
1. For producer/outbound, use `queue/kafkaproducer.StartSuite(...)` for suite-level broker setup and `suite.NewHarness(...)` for case-level isolation.
2. For minimal producer glue-code, use `queue/itest.NewRegistry(...)` with preset handlers: `PlanOutbound`, `AwaitOutbound`, `VerifyOutbound`, `CleanupBroker`.
3. Recommended outbound flow: `prepare(PlanOutbound)` -> `action(SUT publish via PublishJSON/PublishRaw)` -> `await` -> `verify` -> `cleanup`.
4. For consumer/inbound, follow `examples/queue/inbound` flow: `prepare` -> `publish` -> `await` -> `verify`.
5. For success checks, set `assert.response_from_step` to a deterministic step (usually `verify-*`, sometimes `await-*`).
</kafka>

<grpc>
How to test gRPC interactions:
1. Import aliases used in examples:
  1) itestkitgrpc = "github.com/n-r-w/itestkit/grpc" (avoid name clash with "google.golang.org/grpc")
  2) itestkitbufconn = "github.com/n-r-w/itestkit/grpc/bufconn"
2. `assert.code` matches gRPC `codes.Code.String()` exactly (case-sensitive), for example `"Canceled"` (not `"CANCELLED"`).
3. For success assertions, explicitly set `assert.response_from_step` when the target is not the default last `action` step.
4. Use `itestkitbufconn.NewClient(...)` when your harness needs a typed gRPC client directly.
5. Use `itestkitbufconn.NewServer(...)` when your SUT/adapter constructor accepts `target string` and `[]grpc.DialOption`.
6. For adapter-style transport setup, use the dedicated example `examples/extapigrpcadapter`.
7. For standard proto JSON fixtures, rely on the default decode path in `itestkitgrpc.NewHandlerSpec(...)`.
8. If proto fixtures need preprocessing before `protojson.Unmarshal`, set `HandlerSpec.DecodeRequestJSON` and/or `HandlerSpec.DecodeExpectedResponseJSON`.
9. If fixture JSON encodes `google.type.Date` as `YYYY-MM-DD`, use `itestkitgrpc.DecodeProtoJSONWithGoogleDateStrings(...)` as the decode hook.
10. If you need full stable protobuf response assertions, use `itestkitgrpc.NormalizeProtoMessage(...)` or keep `normalize == nil` in `NewHandlerSpec(...)`.
</grpc>

<testcalendar>
How to use `testcalendar`:
1. Use it when JSONC fixtures must stay relative to a shared fixed "today" instead of hardcoded historical dates.
2. Wrap the case source before `LoadCases(...)`:
```go
calendar := testcalendar.New()
cases, err := itestkit.LoadCases(calendar.WrapSource(source), "cases", registry, statusCodec)
```
3. Supported macros:
  1) `<test_date>`
  2) `<test_date+9d>`
  3) `<test_date@+03:00>`
  4) `<test_date+9d@-05:00>`
  5) `<test_timestamp>`
  6) `<test_timestamp+7d20h30m>`
  7) `<test_timestamp@+03:00>`
  8) `<test_timestamp+7d20h30m@-05:00>`
  9) `<test_rfc3339_timestamp>`
  10) `<test_rfc3339_timestamp+7d20h30m>`
  11) `<test_rfc3339_timestamp@+03:00>`
  12) `<test_rfc3339_timestamp+7d20h30m@-05:00>`
4. Macro rules:
  1) the macro must occupy the whole string value; partial interpolation inside a larger string is not supported
  2) `test_date` renders `YYYY-MM-DD` and supports day offsets (`d`) only
  3) `test_timestamp` renders `YYYY-MM-DD HH:MM:SS+TZ` and `test_rfc3339_timestamp` renders RFC3339; both support `d`, `h`, `m` offsets in `d -> h -> m` order without duplicate units
  4) explicit fixed-offset timezone uses suffix `@±HH:MM` after the relative offset, if any
  5) if timezone is omitted, the default fixed anchor timezone `+06:00` is used
  6) inside Mongo-style `{"$date": ...}` only `test_date` is allowed; the selected calendar day may use an explicit timezone, and the rendered value is RFC3339 midnight UTC
5. Fixed anchor: `2026-03-01 03:00:00 +06:00`.
6. `WrapSource(...)` preprocesses fixture JSONC only. If your SUT calculates time-dependent fields using its own clock, pass `testcalendar.FixedNow()` to that clock too. If explicit timezone is different from `+06:00`, convert runtime values to the same timezone before comparing them.
7. For an end-to-end example that combines calendar macros with a fixed application clock, see `examples/bookingcalendar`.
</testcalendar>
