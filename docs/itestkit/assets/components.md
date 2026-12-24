<ext_api>
Keep external API behavior in service-specific handlers and case harnesses. Seed state and plan outbound calls in `prepare`, trigger the operation in `action`, and check calls and side effects in `verify`. For eventual consistency, use an `await` step with a retry policy or loader default. Put response checks on the step that produces them, or set `assert.response_from_step` when the case assertion should target something other than the last output-producing action.
</ext_api>

<httpkit>
Use `github.com/n-r-w/itestkit/v2/httpkit` for inbound HTTP. Register the presets with `httpkit.NewRegistry[C](custom, options...)`, which returns `(itestkit.MapRegistry[C], error)` and rejects custom names that duplicate presets. Pass `nil` for no custom handlers. For manual registration, use `httpkit.NewCallHandler[C](options...)` for `CallHTTP`.

### Transport and case state

- In-process: expose `HTTPHandler() http.Handler` for execution through a recorder. `WithBaseURL` sets the origin used to construct requests for this transport.
- Live: expose `HTTPBaseURL() string`, resolved when the step uses it, and optionally `HTTPClient() *http.Client`. The default client has no cookie jar and does not follow redirects. The preset does not mutate a supplied client.
- When the harness provides both transports, select `WithInProcessTransport()` or `WithLiveTransport()` for `CallHTTP`. A harness providing neither cannot run HTTP presets.
- For cookies, create `httpkit.NewCookieJar()` per case and expose `HTTPCookieJar() *httpkit.CookieJar`. With `use_cookies: true`, do not also set the live client's `Jar`. Use explicit fixture headers rather than automatic CSRF copying when testing missing or incorrect tokens.

### `CallHTTP` pipeline

1. Validate transport capabilities and mutually exclusive input fields. Choose at most one body input and one query input; `wire` requires live transport.
2. Build the URL from `path`, escaping `path_params` by segment and rejecting missing or unused parameters. Set `query` (`QueryValues`, string or string array per key) or `raw_query` (literal query string).
3. Build replayable bytes from `body` (raw JSON), `raw_body` (text), `raw_body_base64` (base64-decoded), or `multipart`. Multipart accepts `fields` and `files`; each file has `field`, `filename`, optional `content_type`, and one source: `text`, `base64`, or a registered `generator` with optional JSON `args`. Register generators with `WithMultipartGenerator(name, generator)`; `FileGenerator` is `func(context.Context, jsontext.Value) ([]byte, string, error)`.
4. Apply `WithDefaultHeaders` and overlay fixture `headers` case-insensitively. Apply generated content type (including multipart boundary). Set `host` or an explicit `Host` header, not both.
5. Attach cookies when `use_cookies` is set. `csrf.cookie` and `csrf.header` copy a stored cookie to a header; a missing cookie or an already-set header fails the step.
6. If `auth` is nonempty, use the signer registered under that name via `WithAuthScheme[C](name, signer)`. `RequestSigner[C]` is `func(context.Context, C, *http.Request, []byte) error`; it sees the completed request and final body bytes.
7. Execute with `method` through the selected transport. `timeout_ms` overrides `WithRequestTimeout` for the step context.
8. Capture and normalize the response, closing its body. `status` is always present; `capture_headers` and `capture_cookies` select optional `headers` and `cookies` (absent selected headers give `[]`). `capture_media_type: true` or `WithCaptureMediaType()` adds `media_type`. A nonempty entity adds `body`, including explicit JSON null.

JSON (`application/json` or `+json`) preserves numeric tokens. `application/x-ndjson` becomes an array of records: one valid JSON value per line, with an optional final newline. Other entities default to trimmed UTF-8 strings (untrimmed in wire mode). For binary or custom formats use `WithBodyNormalizer`; `NormalizeHTTPBody` receives decoded bytes, response metadata, and the request, including optional fixture settings in `response_body`. Return `handled=false` to use default decoding.

Set `wire: {"disable_compression": true}` to inspect the encoded entity without automatic gzip decoding by the HTTP client. `wire: {}` uses the default or supplied transport's compression policy. Both require a cloneable `*http.Transport`. Wire mode adds the nested response `wire` object: `content_encoding`, `transfer_encoding`, `content_length_matches` (omitted for unknown length or `HEAD`), and `decoded_sha256`. Length is checked against bytes exposed by `net/http`; gzip is decoded when necessary before hashing and application-body normalization. This is not a raw network capture.

### SSE and event-driven waits

Expose `HTTPBaseURL() string` and `HTTPSSEStreams() *httpkit.SSEStreams`. Create streams with `httpkit.NewSSEStreams(t)` using the case's `*testing.T`; this binds streams to case lifetime and registers cleanup. Individual operations have deadlines, but the live client timeout does not end a healthy stream between operations.

- `OpenSSE`: `name`, nested HTTP `request`, optional `timeout_ms`. Defaults `Accept` to `text/event-stream` and requires HTTP 200 with that media type. Fails if the name is already open. Do not put it in `await`.
- `ReadSSE`: `name`, positive `count`, optional `event`, `match`, `data_format`, `allow_eof`, `allow_truncation`, and `timeout_ms`. It returns an array of events with `event`, optional `id`, and `data`. Comments are ignored and multiline `data:` is joined. `data_format` defaults to `json`; use `text` for literal data. `event` filters by type; `match` applies a partial comparison to the event data. `allow_eof` permits early clean EOF; `allow_truncation` permits discarding an unfinished last frame. Neither accepts timeout as EOF.
- `CloseSSE`: `name`. Idempotently closes the named stream. A closed or retired name can be reopened.
- `WaitForHTTPState`: `stream`, nested `request`, `expect`, optional `event`, `event_match`, `expect_mode`, and `timeout_ms`. Under a single deadline it observes HTTP state and, only on a mismatch, waits for a matching SSE event before observing again. Default `expect_mode` is `partial`; it returns the matching HTTP response and retains the last mismatch in timeout diagnostics. A missing stream or invalid request/expectation fails rather than polling. Do not wrap it in `await`.
</httpkit>

<httpmock>
Use `github.com/n-r-w/itestkit/v2/httpmock`. Create `NewServer(t)` or `NewPassThroughServer(t, handler)` if the system under test needs a URL. For in-process requests, use `NewHandler()` or `NewPassThroughHandler(handler)`; neither listens and both return an empty `URL()`. Pass-through mocks delegate matching requests to the supplied handler. Use `WithMaxRequestBodyBytes` to bound request capture.

- Register `PlanHTTPCalls`, `AwaitHTTPCalls`, and `VerifyHTTPCalls` with `httpmock.NewRegistry[C](customHandlers...)`, which returns `(itestkit.MapRegistry[C], error)`. Use no argument when there are no custom handlers.
- For an omitted or empty fixture `target`, expose `HTTPMock() *httpmock.Server`. For a nonempty `target`, expose `HTTPMockByName(name string) (*httpmock.Server, error)`. Named-only harnesses need no default provider. Put `target` in the fixture request, not in the Go `Plan`; if present, it must be a string, not `null`. Plan requests require a `calls` array and may set `ordering`; await and verify requests just select the target.
- Each call can use `name`, `method`, `path`, `query`, `query_mode`, `headers`, `headers_mode`, `headers_present`, `expected_count`, and `count_mode`. Query/header modes are `exact` (default) or `subset`; `headers_present` checks presence without comparing values. Ordering is `any` (default) or `strict`. Count mode is `exact` (default) or `at_least`.
- Select at most one call body condition: `body` (exact JSON), `body_subset`, `raw_body` (exact text), `form_body` (exact form), or `form_body_subset`. Stub fields are `response.status`, `response.headers`, and one of `response.body` or `response.raw_body`.
- Use `calls: []` for a planned zero-call assertion. Unexpected requests with successfully captured bodies yield HTTP 500 and fail verification. An unplanned server fails `AwaitHTTPCalls` and `VerifyHTTPCalls` even if it saw no calls; plan and verify the same target.
- In await and verify results, `observed_requests` captures nonempty UTF-8 request bodies as `body` strings. For invalid UTF-8, captures use standard padded base64 in `body_base64` and omit `body`. Matching and pass-through still use the original bytes.
- Body capture failures retain request metadata and set `body_error` in the observed entry. Oversized bodies return HTTP 413; other read failures return HTTP 400. Neither can satisfy a planned call, and both are reported by await and verify.
</httpmock>

<sqlcheck>
Use `github.com/n-r-w/itestkit/v2/sqlcheck` with a `database/sql` driver supplied by the test. Register `ExecSQL` and `QuerySQL` via `sqlcheck.NewRegistry[C]()`. Expose `AcquireSQLDB(context.Context) (*sql.DB, func() error, error)` on the harness, or embed/delegate to `sqlcheck.StaticDB{DB: db}` for a shared pool with no per-operation release. Calls are context-bound and independent; there is no transaction affinity across steps. Query rows close before the optional release callback.

- Both handlers require a non-blank `sql` string and accept optional positional `args`. Args accept only JSON scalars. Exact integral numbers must fit `int64`; fractional numbers use `float64`. Invalid `sql`, `args`, or `format` fail during fixture decoding, before database acquisition or retries, and cannot satisfy `expect_error`.
- `ExecSQL` returns `rows_affected` when the driver reports it; otherwise that field is omitted.
- `QuerySQL` accepts `format: "rows"` (also the default when omitted) or `format: "column"`. Rows return `{"rows": [...]}` keyed by column names; alias duplicate names in SQL. Column format requires one column and returns `{"values": [...]}`. Empty result arrays are `[]`.
- Result cells preserve SQL NULL as JSON null, format `time.Time` as RFC3339 with nanosecond precision, and convert UTF-8 bytes to strings. Finite numbers become `JSONNumber` without rounding unsigned integers or widening `float32` formatting. Driver-provided decimal strings stay strings. Encode binary cells in SQL before selecting them.
</sqlcheck>

<queue>
Use `github.com/n-r-w/itestkit/v2/queue/itest` to add broker-neutral handlers and `github.com/n-r-w/itestkit/v2/queue/probe` for outbound expectations and evaluation. Compose inbound and outbound registries when the harness implements both contracts.

- `NewInboundRegistry[C InboundHarness]()` registers `PublishMessage` and `PublishBatch`. The harness methods are `PublishMessage(context.Context, PublishRequest) (PublishResult, error)` and `PublishBatch(context.Context, []PublishRequest) ([]PublishResult, error)`. Every message requires a nonempty `topic` and may include `key`, `headers`, `payload` (JSON, including explicit `null`) or `raw_payload` (literal string). `PublishResult` reports `topic` and optional `partition`, `offset`, and `metadata`; positions need not be provided by every broker. Batch requests require a `records` array (`[]` is valid), and every record is validated before publishing. Successful results use `{"records": [...]}` in input order. A partial broker failure fails the step; there are no hidden retries.
- `NewOutboundRegistry[C OutboundHarness]()` registers `PlanOutbound`, `AwaitOutbound`, `VerifyOutbound`, and `CleanupBroker`. Use `NewRegistry[C](customHandlers)` from `queue/itest` to register outbound and custom handlers together; it returns `(itestkit.MapRegistry[C], error)` and rejects duplicate names. Run `PlanOutbound` before the action that emits messages. Supply a `probe.OutboundExpectation` directly as the request: `topic`, `expected_count`, and optional `key`, `headers`, `headers_mode` (`exact` or `subset`), and `ordering` (`any` or `strict`). For positive counts use exactly one of `payload` and `payload_subset`; omit both for zero counts. Await, verify, and cleanup take empty requests. Keep a final `VerifyOutbound` step even when using `AwaitOutbound` as a readiness check.
</queue>

<kafka>
Use `github.com/n-r-w/itestkit/queue/kafka/v2` when the broker must be real. Call `kafka.StartSuite(ctx, opts...)` to start one container per suite; `WithImage(string)` selects the container image. `WithClusterID(string)` forwards to the testcontainers Kafka module's `WithClusterID` option, which sets the container's `CLUSTER_ID` environment variable. In `testcontainers-go/modules/kafka@v0.45.0`, the `confluent-local` startup script still formats storage with a random UUID. Use `suite.NewHarness(caseNamespace)` to get a case helper implementing both queue interfaces. Harnesses get unique topic namespaces, even when case names sanitize to the same prefix.

- Inbound: before starting the application's consumer, call `harness.EnsureTopics(ctx, logicalNames...)` to get a `map[string]string` of logical to physical names. Give the consumer those physical names, and use logical names in `PublishMessage` or `PublishBatch` fixtures. Results report the logical `topic`, Kafka `partition` and `offset`, and `metadata.physical_topic`. `payload` and `raw_payload` are mutually exclusive. Cancellation can leave publication indeterminate, and a failed batch does not roll back earlier records. See the [Kafka inbound example](../examples/queue/inbound/kafka) for fixture-driven provisioning and publication.
- Outbound: configure the application's producer with the per-case physical topic (`harness.ResolveTopic(logicalName)`). Plan, await, and verify with logical names. Use `CleanupBroker` for case clients/readers and `suite.Close(ctx)` in suite teardown to terminate the container.
</kafka>

<grpc>
Import `github.com/n-r-w/itestkit/grpc/v2` (for example as `itestkitgrpc`) and `github.com/n-r-w/itestkit/grpc/v2/bufconn` when needed. Load with `itestkit.WithStatusCodec(itestkitgrpc.StatusCodec{})` and run with `itestkit.WithErrorInspector(itestkitgrpc.ErrorInspector{})`. Use case-sensitive `codes.Code.String()` names in fixture codes (for example, `OK`, `Canceled`, or `Unavailable`).

- Use `bufconn.NewClient(t, register, newClient, opts...)` to get a typed in-memory client. Use `bufconn.NewServer(t, register, opts...)` if the adapter needs `Target()` and `DialOptions()` rather than a ready-made client.
- Register `map[string]itestkitgrpc.HandlerSpec[C]` via `itestkitgrpc.NewRegistry`. `NewUnarySpec(name, invoke, normalize)` allocates request/response messages from pointer-constrained protobuf types; `invoke` is `func(context.Context, C, PReq) (PResp, error)`. `NewUnaryClientSpec(name, extract, method, normalize, opts...)` accepts an unbound generated method with signature `func(Client, context.Context, PReq, ...grpc.CallOption) (PResp, error)` and `extract func(C) Client`. Both return `HandlerSpec[C]`. `NewHandlerSpec` remains available for explicit allocation callbacks.
- Default decoding uses `DecodeProtoJSON`. Set `HandlerSpec.DecodeRequestJSON` and/or `DecodeExpectedResponseJSON` for preprocessing; for `google.type.Date` strings like `YYYY-MM-DD`, use `DecodeProtoJSONWithGoogleDateStrings`. This also works for map values that are dates or messages containing dates.
- With a nil normalizer, unary specs default to `NormalizeProtoMessage`, using proto field names. Call `NormalizeProtoMessageWithOptions(msg proto.Message, opts protojson.MarshalOptions) (any, error)` to apply caller-supplied options; protobuf 64-bit integer strings remain strings. Use `NormalizeValue(value any) (any, error)` for composite Go values with nested protobuf messages; it honors JSON struct tags and detects cycles. Keep fields consumed by templates intact when adding derived values.
</grpc>

<testcalendar>
Use `github.com/n-r-w/itestkit/v2/testcalendar` when fixtures are relative to a fixed test clock (`2026-03-01 03:00:00 +06:00`). Wrap the case source before loading it:

```go
calendar := testcalendar.New()
cases, err := itestkit.LoadCases(calendar.WrapSource(source), "cases", registry)
```

- Use `<test_date>`, `<test_timestamp>`, or `<test_rfc3339_timestamp>` as a whole string value. They render `YYYY-MM-DD`, `YYYY-MM-DD HH:MM:SS+TZ`, or RFC3339 respectively.
- `test_date` accepts day offsets only. Timestamp macros accept `d`, `h`, and `m` in that order without duplicate units. A fixed-offset `@±HH:MM` suffix follows any offset; the default timezone is `+06:00`. For example, `<test_timestamp+7d20h30m@-05:00>` sets both offset and timezone.
- In a Mongo-style `{"$date": ...}` value use `test_date` only; the selected day renders as midnight UTC.
- `WrapSource` standardizes comments and trailing commas in `.jsonc` files via `hujson`; it does not change the application's clock. If the application computes time-dependent values, inject `testcalendar.FixedNow()` and align timezones before comparing formatted values.
</testcalendar>
