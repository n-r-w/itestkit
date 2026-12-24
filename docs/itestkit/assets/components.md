<components>

Paths in this reference are relative to the `itestkit` skill directory.

<ext_api>
1. Keep external API behavior in service-specific handlers and case harnesses.
2. Seed state and plan outbound calls in `prepare`, trigger the operation in `action`, and verify calls and side effects in `verify` (or poll with `await` for eventual consistency).
3. Assert responses either on the producing step via `expect` or in top-level `assert.response` (setting `assert.response_from_step` when targeting a step other than the last output-producing `action`).
</ext_api>

<httpkit>
1. Module and registration (`github.com/n-r-w/itestkit/v2/httpkit`):
   1) Register all HTTP and SSE presets with `httpkit.NewRegistry[C](custom, options...)`, which returns `(itestkit.MapRegistry[C], error)` and rejects custom names that collide with presets (pass `nil` when no custom handlers are needed).
   2) Register only `CallHTTP` manually with `httpkit.NewCallHandler[C](options...)`.
2. Transport and per-case state:
   1) In-process transport: expose `HTTPHandler() http.Handler` and optionally set `WithBaseURL` for request origin construction.
   2) Live transport: expose `HTTPBaseURL() string` (resolved per step) and optionally `HTTPClient() *http.Client`; the default client disables redirects and has no cookie jar, and supplied clients are never mutated.
   3) Dual-capability harnesses (implementing both `HTTPHandler()` and `HTTPBaseURL()`) must disambiguate explicitly: pass `WithInProcessTransport()` or `WithLiveTransport()` for `CallHTTP`, and pass `WithLiveTransport()` to use SSE or `WaitForHTTPState` presets.
   4) Cookies: create `httpkit.NewCookieJar()` per case and expose `HTTPCookieJar() *httpkit.CookieJar`; with `use_cookies: true`, do not also set `Jar` on a custom live `*http.Client`, and use explicit fixture headers instead of automatic CSRF copying when testing missing or invalid CSRF tokens.
3. `CallHTTP` request pipeline and validation:
   1) Deterministic fixture checks (mutually exclusive body or query inputs, invalid request fields, and `wire` requiring live transport) run at decode time; transport selection, signing, and I/O run at invocation time.
   2) URL construction escapes `path_params` by segment (rejecting missing or unused parameters) and accepts either `query` (`QueryValues`: string or string array per key) or `raw_query` (literal query string).
   3) Request bodies accept at most one of `body` (raw JSON), `raw_body` (text), `raw_body_base64` (base64-decoded bytes), or `multipart` (`fields` and `files`, each file having `field`, `filename`, optional `content_type`, and one of `text`, `base64`, or a `generator` registered via `WithMultipartGenerator(name, func(context.Context, jsontext.Value) ([]byte, string, error))` with optional JSON `args`).
   4) `WithDefaultHeaders` applies defaults overlaid case-insensitively by fixture `headers`, followed by generated content type (including multipart boundary) and `host` (mutually exclusive with an explicit `Host` header).
   5) When `use_cookies` is set, stored cookies attach and `csrf.cookie`/`csrf.header` copy the named cookie into the header (failing if the cookie is missing or the header is already set).
   6) Nonempty `auth` invokes the signer registered via `WithAuthScheme[C](name, func(context.Context, C, *http.Request, []byte) error)` with the completed request and final replayable body bytes.
   7) `timeout_ms` overrides `WithRequestTimeout` for the step context.
4. `CallHTTP` response capture and wire mode:
   1) Always captures `status`; `capture_headers` and `capture_cookies` add `headers` (absent requested headers become `[]`) and `cookies`; `capture_media_type: true` or `WithCaptureMediaType()` adds `media_type`; nonempty bodies add `body` (including explicit JSON `null`).
   2) JSON (`application/json` or `+json`) preserves lossless numeric tokens; `application/x-ndjson` decodes to an array with one valid JSON value per line; other bodies decode as trimmed UTF-8 strings (untrimmed in wire mode).
   3) Custom or binary responses use `WithBodyNormalizer` (`NormalizeHTTPBody` receives decoded bytes, response metadata, and request including optional `response_body` config; return `handled=false` to fall back to default decoding).
   4) Live `wire: {}` (default compression policy) or `wire: {"disable_compression": true}` (inspect encoded bytes without automatic gzip decoding) requires a cloneable `*http.Transport` and adds `wire` (`content_encoding`, `transfer_encoding`, `content_length_matches` omitted for unknown length or `HEAD`, and `decoded_sha256`); wire mode inspects `net/http`-observable bytes, not raw TCP capture.
5. Stateful SSE and `WaitForHTTPState`:
   1) Expose `HTTPBaseURL() string` and `HTTPSSEStreams() *httpkit.SSEStreams` created with `httpkit.NewSSEStreams(t)` so streams bind to case lifetime and auto-close on test cleanup; live client timeouts do not kill idle streams between steps.
   2) `OpenSSE`: takes `name`, nested `request`, and optional `timeout_ms`; defaults `Accept` to `text/event-stream`, requires HTTP 200 with that media type, fails if `name` is already open, and is disallowed inside `await`.
   3) `ReadSSE`: takes `name`, positive `count`, and optional `event`, `match`, `data_format` (`json` default or `text`), `allow_eof`, `allow_truncation`, and `timeout_ms`; ignores keepalive comments, joins multiline `data:`, returns `{event, id?, data}` entries, and distinguishes clean EOF, truncation, decode errors, and timeouts.
   4) `CloseSSE`: takes `name` and idempotently closes the stream so `name` can be reopened.
   5) `WaitForHTTPState`: takes `stream`, nested `request`, `expect`, and optional `event`, `event_match`, `expect_mode` (`partial` default or `exact`), and `timeout_ms`; shares one deadline across HTTP checks and SSE wakeups, returns the matched response or joins timeout counts with the last mismatch diff, fails fast on missing/closed stream or invalid fixture/expectation, and is disallowed inside `await`.
</httpkit>

<httpmock>
1. Module and constructors (`github.com/n-r-w/itestkit/v2/httpmock`):
   1) Use `NewServer(t)` or `NewPassThroughServer(t, handler)` when the system under test needs a listener URL.
   2) Use `NewHandler()` or `NewPassThroughHandler(handler)` for listener-free in-process testing (`URL()` is empty).
   3) Bound request body capture with `WithMaxRequestBodyBytes`.
2. Registry and target dispatch:
   1) Register `PlanHTTPCalls`, `AwaitHTTPCalls`, and `VerifyHTTPCalls` with `httpmock.NewRegistry[C](customHandlers...)`, which returns `(itestkit.MapRegistry[C], error)` and rejects duplicate names (omit arguments when no custom handlers are needed).
   2) Expose `HTTPMock() *httpmock.Server` for omitted/empty fixture `target` and `HTTPMockByName(name string) (*httpmock.Server, error)` for nonempty `target` (named-only harnesses need no default provider).
   3) Place `target` in the fixture request envelope, not on `httpmock.Plan`; if present, `target` must be a string (not `null`).
3. Plans, matching, and verification:
   1) Plan requests require a `calls` array (`calls: []` for a planned zero-call check) and optional `ordering` (`any` default or `strict`); await and verify requests select only the optional target.
   2) Each call expectation supports `name`, `method`, `path`, `query`, `query_mode`, `headers`, `headers_mode`, `headers_present`, `expected_count`, `count_mode` (`exact` default or `at_least`), at most one body condition (`body`, `body_subset`, `raw_body`, `form_body`, `form_body_subset`), and stub `response` (`status`, `headers`, and one of `body` or `raw_body`).
   3) An unplanned server fails `AwaitHTTPCalls` and `VerifyHTTPCalls` even with zero observed calls.
4. Observed request capture and errors:
   1) Unexpected requests with valid captures return HTTP 500 and fail verification.
   2) In `observed_requests`, valid UTF-8 bodies serialize as `body`, while invalid UTF-8 bytes serialize as standard padded base64 in `body_base64` (omitting `body`); matching and pass-through still use the original bytes.
   3) Oversized bodies return HTTP 413 and other body read failures return HTTP 400, recording request metadata and `body_error` before responding; such captures never match planned calls and fail both await and verify.
</httpmock>

<sqlcheck>
1. Module and wiring (`github.com/n-r-w/itestkit/v2/sqlcheck`):
   1) Register `ExecSQL` and `QuerySQL` with `sqlcheck.NewRegistry[C]()` using any test-supplied `database/sql` driver.
   2) Expose `AcquireSQLDB(context.Context) (*sql.DB, func() error, error)` on the harness, or embed `sqlcheck.StaticDB{DB: db}` for a caller-owned shared pool with no per-operation release.
   3) Operations are context-bound and independent with no cross-step transaction affinity; query rows always close before invoking the release callback.
2. Fixture validation and execution:
   1) Both handlers require nonblank `sql` and accept optional positional `args` (array of JSON scalars; explicit `args: null` is rejected; exact integers must fit `int64`, fractional values use `float64`); invalid `sql`, `args`, or `format` fail during decoding before DB acquisition or retries and cannot satisfy `expect_error`.
   2) `ExecSQL` returns `rows_affected` when supported by the driver and omits it otherwise.
   3) `QuerySQL` supports `format: "rows"` (default, returning `{"rows": [...]}` with unique column names) and `format: "column"` (single column, returning `{"values": [...]}`); empty results return `[]`.
3. Result normalization maps SQL `NULL` to JSON `null`, formats `time.Time` as `RFC3339Nano`, converts valid UTF-8 `[]byte` to strings (encode binary columns in SQL before selecting), converts finite numbers to lossless `JSONNumber` (preserving `uint64` and `float32` width), and preserves driver decimal strings as strings.
</sqlcheck>

<queue>
1. Broker-neutral packages: use `github.com/n-r-w/itestkit/v2/queue/itest` for handlers and `github.com/n-r-w/itestkit/v2/queue/probe` for outbound expectations; combine inbound and outbound registries via `ComposeRegistries` when a harness implements both.
2. Inbound publishing (`NewInboundRegistry[C InboundHarness]()` -> `PublishMessage`, `PublishBatch`):
   1) Implement `PublishMessage(context.Context, PublishRequest) (PublishResult, error)` and `PublishBatch(context.Context, []PublishRequest) ([]PublishResult, error)`.
   2) Each record requires a nonblank `topic`, allows optional `key` and `headers`, and allows at most one of `payload` (JSON, including explicit `null`) or `raw_payload` (literal string); `PublishBatch` requires a `records` array (`[]` is valid) and validates every record before invoking the harness.
   3) `PublishResult` returns `topic` plus optional `partition`, `offset`, and `metadata`; `PublishBatch` returns `{"records": [...]}` in order and fails immediately on broker error without hidden retries.
3. Outbound verification (`NewOutboundRegistry[C OutboundHarness]()` or `NewRegistry[C](customHandlers)` -> `PlanOutbound`, `AwaitOutbound`, `VerifyOutbound`, `CleanupBroker`):
   1) `NewRegistry[C](customHandlers)` returns `(itestkit.MapRegistry[C], error)` and rejects duplicate names.
   2) Run `PlanOutbound` before the emitting action with a `probe.OutboundExpectation` (`topic`, `expected_count`, optional `key`, `headers`, `headers_mode`, `ordering`, and for positive counts exactly one of `payload` or `payload_subset`, omitting both for zero counts).
   3) `AwaitOutbound`, `VerifyOutbound`, and `CleanupBroker` take `{}`; keep a final `VerifyOutbound` step even when using `AwaitOutbound` for readiness.
</queue>

<kafka>
1. Suite and harness lifecycle (`github.com/n-r-w/itestkit/queue/kafka/v2`):
   1) Start one container per suite with `kafka.StartSuite(ctx, opts...)` (`WithImage(string)` selects the image; `WithClusterID(string)` forwards `CLUSTER_ID` to `testcontainers-go/modules/kafka.WithClusterID`, noting that in `v0.45.0` the `confluent-local` starter script still formats storage with a random UUID) and call `suite.Close(ctx)` in suite teardown.
   2) Create case harnesses via `suite.NewHarness(caseNamespace)`, which implements both `InboundHarness` and `OutboundHarness` with unique per-case topic namespaces bounded to Kafka's 249-character limit.
2. Inbound usage:
   1) Call `harness.EnsureTopics(ctx, logicalNames...)` before starting the consumer to obtain the logical-to-physical topic map, pass physical names to the consumer, and use logical names in `PublishMessage` or `PublishBatch` fixtures.
   2) Results report logical `topic`, real `partition` and `offset`, and `metadata.physical_topic`; context cancellation can leave publication indeterminate and failed batches do not roll back earlier records (see `examples/queue/inbound/kafka`).
3. For outbound usage, configure the producer with `harness.ResolveTopic(logicalName)`, reference logical names in fixtures, and use `CleanupBroker` to close per-case clients and readers.
</kafka>

<grpc>
1. Module and status wiring (`github.com/n-r-w/itestkit/grpc/v2`, `github.com/n-r-w/itestkit/grpc/v2/bufconn`):
   1) Load with `itestkit.WithStatusCodec(itestkitgrpc.StatusCodec{})` and run with `itestkit.WithErrorInspector(itestkitgrpc.ErrorInspector{})`, using case-sensitive `codes.Code.String()` names (for example, `OK`, `Canceled`, or `Unavailable`).
   2) Use `bufconn.NewClient(t, register, newClient, opts...)` for an in-memory typed client, or `bufconn.NewServer(t, register, opts...)` when an adapter needs `Target()` and `DialOptions()`.
2. Handler specs and registries:
   1) Register `map[string]itestkitgrpc.HandlerSpec[C]` with `itestkitgrpc.NewRegistry`.
   2) Use `NewUnarySpec(name, invoke, normalize)` for pointer-constrained request/response allocation, `NewUnaryClientSpec(name, extract, method, normalize, opts...)` to bind generated variadic client methods directly, or `NewHandlerSpec` for explicit factories.
3. Decoding and normalization:
   1) Default decoding uses `DecodeProtoJSON`; set `DecodeRequestJSON` or `DecodeExpectedResponseJSON` to `DecodeProtoJSONWithGoogleDateStrings` to accept `YYYY-MM-DD` strings for `google.type.Date` (including lists and map values).
   2) A `nil` normalizer defaults to `NormalizeProtoMessage` (`UseProtoNames: true`); use `NormalizeProtoMessageWithOptions(msg, opts)` for custom `protojson.MarshalOptions` (preserving protobuf 64-bit integer strings) and `NormalizeValue(value)` for composite Go structs, maps, and slices with nested protobuf messages (honoring JSON tags and rejecting cycles).
</grpc>

<testcalendar>
1. Wrap the fixture source with `github.com/n-r-w/itestkit/v2/testcalendar` when fixtures depend on the fixed reference clock (`2026-03-01 03:00:00 +06:00`):
   ```go
   calendar := testcalendar.New()
   cases, err := itestkit.LoadCases(calendar.WrapSource(source), "cases", registry)
   ```
2. Supported whole-string macros are `<test_date>` (`YYYY-MM-DD`, day offsets only), `<test_timestamp>` (`YYYY-MM-DD HH:MM:SS+TZ`), and `<test_rfc3339_timestamp>` (RFC3339):
   1) Timestamp macros accept `d`, `h`, and `m` offsets in that order without duplicate units, followed by an optional `@±HH:MM` fixed offset (default `+06:00`; for example, `<test_timestamp+7d20h30m@-05:00>`).
   2) Inside a Mongo-style `{"$date": ...}` object, use `test_date` only (renders as midnight UTC).
3. `WrapSource` standardizes `.jsonc` comments and trailing commas via `hujson`; inject `testcalendar.FixedNow()` into the system under test whenever application logic reads current time.
</testcalendar>

</components>
