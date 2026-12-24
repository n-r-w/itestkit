# itestkit v2 examples

Run these commands from this directory with Go 1.27:

```sh
go test -race -count=1 ./...
go test -race -count=1 -tags=integration ./queue/inbound/...
go test -race -count=1 -tags=integration ./queue/outbound/...
```

The first command runs all fast examples without Docker, including the in-memory inbound queue example. The tagged commands run the Kafka inbound and outbound examples and require a running Docker daemon.

| Directory | Demonstrates |
| --- | --- |
| `bookingcalendar` | Calendar macros and a shared fixture/application clock. |
| `custom` | Matchers, per-step expectations, inline templates, and retries. |
| `extapiasync`, `extapisync` | In-memory asynchronous and synchronous outbound API flows. |
| `extapigrpcadapter`, `extapigrpcsync` | Adapter-style and synchronous outbound gRPC calls over bufconn. |
| `grpc` | A unary gRPC health check over bufconn. |
| `httpkit` | In-process cookies, CSRF, and body normalization, plus wire capture against a loopback server. |
| `httpmock` | Named outbound HTTP targets, expected calls, and a zero-call plan. |
| `queue/inbound` | In-memory message publishing, consumer retries, and persistence verification. |
| `queue/inbound/kafka` | Provisioning a real topic, publishing by logical name, and checking the Kafka acknowledgment with Docker. |
| `queue/outbound` | Planning and verifying Kafka producer traffic with Docker. |
| `real` | A service with gRPC, an external API, and in-memory persistence. |
| `sqlcheck` | Parameterized `ExecSQL` and `QuerySQL` checks with a standard-library SQL driver fake. |
