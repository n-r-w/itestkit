package itestkit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// v2Fixture puts a fixture in a real in-memory filesystem.
func v2Fixture(raw string) fstest.MapFS {
	return fstest.MapFS{"case.jsonc": &fstest.MapFile{Data: []byte(raw), Mode: 0, ModTime: time.Time{}, Sys: nil}}
}

// TestV2FixturePresence verifies fixture presence, status defaults, and retry policy rules.
func TestV2FixturePresence(t *testing.T) {
	t.Parallel()
	// Arrange
	registry := NewMapRegistry(map[string]Handler[any]{"run": JSONHandler(func(_ context.Context, _ any, req any) (any, error) { return req, nil })})
	checks := []struct {
		name, fixture string
		valid         bool
	}{
		{name: "omitted assert", fixture: `{"name":"x","steps":[{"id":"a","kind":"prepare","handler":"run","request":null,"expect":null}]}`, valid: true},
		{name: "explicit null assert", fixture: `{"name":"x","assert":null,"steps":[{"id":"a","kind":"action","handler":"run","request":null,"expect":null}]}`, valid: false},
		{name: "empty assert", fixture: `{"name":"x","assert":{},"steps":[{"id":"a","kind":"action","handler":"run","request":null,"expect":null}]}`, valid: false},
		{name: "no expectations", fixture: `{"name":"x","steps":[{"id":"a","kind":"action","handler":"run","request":null}]}`, valid: false},
		{name: "explicit null response", fixture: `{"name":"x","assert":{"code":"OK","response":null},"steps":[{"id":"a","kind":"action","handler":"run","request":null}]}`, valid: true},
		{name: "omitted response", fixture: `{"name":"x","assert":{"code":"OK"},"steps":[{"id":"a","kind":"action","handler":"run","request":null,"expect":null}]}`, valid: true},
		{name: "mode without expect", fixture: `{"name":"x","assert":{"code":"OK","response":null},"steps":[{"id":"a","kind":"action","handler":"run","request":null,"expect_mode":"exact"}]}`, valid: false},
		{name: "explicit empty mode", fixture: `{"name":"x","steps":[{"id":"a","kind":"action","handler":"run","request":null,"expect":null,"expect_mode":""}]}`, valid: false},
		{name: "response mode without response", fixture: `{"name":"x","assert":{"code":"OK","response_mode":null},"steps":[{"id":"a","kind":"action","handler":"run","request":null,"expect":null}]}`, valid: false},
		{name: "cleanup expectations forbidden", fixture: `{"name":"x","assert":{"code":"OK","response":null},"steps":[{"id":"a","kind":"cleanup","handler":"run","request":null,"expect":null}]}`, valid: false},
		{name: "dotted step id", fixture: `{"name":"x","assert":{"code":"OK","response":null},"steps":[{"id":"a.b","kind":"action","handler":"run","request":null}]}`, valid: false},
		{name: "retry default", fixture: `{"name":"x","steps":[{"id":"a","kind":"await","handler":"run","request":null,"expect":null}]}`, valid: true},
		{name: "retry without cap", fixture: `{"name":"x","steps":[{"id":"a","kind":"await","handler":"run","request":null,"expect":null,"retry":{"timeout_ms":100,"interval_ms":1}}]}`, valid: true},
		{name: "explicit zero cap", fixture: `{"name":"x","steps":[{"id":"a","kind":"await","handler":"run","request":null,"expect":null,"retry":{"timeout_ms":100,"interval_ms":1,"max_attempts":0}}]}`, valid: false},
		{name: "explicit null cap", fixture: `{"name":"x","steps":[{"id":"a","kind":"await","handler":"run","request":null,"expect":null,"retry":{"timeout_ms":100,"interval_ms":1,"max_attempts":null}}]}`, valid: false},
		{name: "explicit policy cannot inherit", fixture: `{"name":"x","steps":[{"id":"a","kind":"await","handler":"run","request":null,"expect":null,"retry":{"interval_ms":1}}]}`, valid: false},
		{name: "explicit expectation zero", fixture: `{"name":"x","steps":[{"id":"a","kind":"action","handler":"run","request":0,"expect":0}]}`, valid: true},
		{name: "success error status forbidden", fixture: `{"name":"x","steps":[{"id":"a","kind":"action","handler":"run","request":{},"expect_error":{"code":"OK"}}]}`, valid: false},
	}
	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Act
			cases, err := LoadCases(v2Fixture(tc.fixture), ".", registry, WithDefaultAwaitRetry(AwaitRetry{TimeoutMS: 100, IntervalMS: 1, MaxAttempts: 0}))

			// Assert
			if !tc.valid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			RunCases(t, cases, NoopLifecycle(), newV2Harness(t))
		})
	}
}

// TestV2SourcesAndSkip verifies source ordering, duplicate provenance, and skip-before-harness.
func TestV2SourcesAndSkip(t *testing.T) {
	t.Parallel()
	// Arrange
	registry := NewMapRegistry(map[string]Handler[any]{"run": JSONHandler(func(_ context.Context, _ any, req any) (any, error) { return req, nil })})
	sources := []SourceRoot{
		{Name: "empty", Source: fstest.MapFS{}, RootDir: "."},
		{Name: "z-source", Source: v2Fixture(`{"name":"z","description":"live only","labels":["live"],"steps":[{"id":"a","kind":"verify","handler":"run","request":null,"expect":null}]}`), RootDir: "."},
		{Name: "a-source", Source: v2Fixture(`{"name":"a","steps":[{"id":"a","kind":"verify","handler":"run","request":null,"expect":null}]}`), RootDir: "."},
	}
	// Act
	cases, err := LoadCasesFromSources(registry, sources)
	_, duplicate := LoadCasesFromSources(registry, append(sources, SourceRoot{Name: "", Source: sources[1].Source, RootDir: "."}))

	// Assert
	require.NoError(t, err)
	require.Len(t, cases, 2)
	require.Equal(t, "z", cases[0].Name)
	require.Equal(t, []string{"live"}, cases[0].Labels)
	require.ErrorContains(t, duplicate, "z-source")
	require.ErrorContains(t, duplicate, "3")
	factory := newV2Harness(t)
	RunCases(t, cases, NoopLifecycle(), factory, WithCaseSkip(func(info CaseInfo) (bool, string) {
		if info.Name == "z" {
			require.Equal(t, "live only", info.Description)
			return true, "live only"
		}
		return false, ""
	}))
}

// TestV2ProjectionAndTemplates checks the same immutable output across requests and expectations.
func TestV2ProjectionAndTemplates(t *testing.T) {
	t.Parallel()
	// Arrange
	fixture := v2Fixture(`{
  "name":"projection","steps":[
   {"id":"a","kind":"action","handler":"source","request":{},"expect_mode":"partial","expect":{"id":9007199254740993}},
   {"id":"b","kind":"action","handler":"echo","request":{"id":"{{steps.a.response.id}}","text":"id=\u007b\u007bsteps.a.response.id}}/{{steps.a.response.flag}}/{{rules.txt}}/\\{\\{steps.literal}}","object":"{{steps.a.response.object}}"},
    "expect":{"id":9007199254740993,"text":{"$matches":"^id={{steps.a.response.id}}/true/"},"object":"{{steps.a.response.object}}"}}
  ],"assert":{"code":"OK","response_mode":"partial","response":{"text":{"$contains":"{{rules.txt}}/\\{\\{steps.literal}}"},"object":"{{steps.a.response.object}}"}}
 }`)
	registry := NewMapRegistry(map[string]Handler[any]{
		"source": JSONHandler(func(_ context.Context, _ any, _ struct{}) (jsontext.Value, error) {
			return jsontext.Value(`{"id":9007199254740993,"flag":true,"object":{"$present":true}}`), nil
		}),
		"echo": JSONHandler(func(_ context.Context, _ any, req jsontext.Value) (jsontext.Value, error) { return req, nil }),
	})
	// Act
	cases, err := LoadCases(fixture, ".", registry)

	// Assert
	require.NoError(t, err)
	RunCases(t, cases, NoopLifecycle(), newV2Harness(t))
}

// TestV2FailureProvenance ensures framework, mismatch, cleanup and timeout errors cannot satisfy status assertions.
func TestV2FailureProvenance(t *testing.T) {
	t.Parallel()
	// Arrange
	checks := []struct {
		name, steps, assertion, diagnostic string
		inspect                            bool
	}{
		{name: "mismatched step status", steps: `{"id":"a","kind":"action","handler":"invoke","request":"error","expect_error":{"code":"DeadlineExceeded"}}`, assertion: `{"code":"ERROR"}`, diagnostic: "DeadlineExceeded", inspect: true},
		{name: "matched step error still runs cleanup", steps: `{"id":"a","kind":"action","handler":"invoke","request":"error","expect_error":{"code":"ERROR"}},{"id":"b","kind":"cleanup","handler":"invoke","request":"cleanup"}`, assertion: `{"code":"OK"}`, diagnostic: "cleanup", inspect: true},
		{name: "consumed error cannot satisfy top-level status", steps: `{"id":"a","kind":"action","handler":"invoke","request":"error","expect_error":{"code":"ERROR"}}`, assertion: `{"code":"ERROR"}`, diagnostic: "got nil", inspect: true},
		{name: "framework error cannot satisfy status", steps: `{"id":"a","kind":"action","handler":"invoke","request":"{{steps.missing.response}}"}`, assertion: `{"code":"ERROR"}`, diagnostic: "missing", inspect: false},
		{name: "expired deadline cannot satisfy await", steps: `{"id":"a","kind":"await","handler":"invoke","request":"deadline","expect_error":{"code":"DeadlineExceeded"},"retry":{"timeout_ms":4,"interval_ms":1}}`, assertion: `{"code":"OK"}`, diagnostic: "retry exhausted", inspect: false},
		{name: "retry exhaustion cannot satisfy status", steps: `{"id":"a","kind":"await","handler":"invoke","request":"error","retry":{"timeout_ms":500,"interval_ms":1,"max_attempts":1}}`, assertion: `{"code":"ERROR"}`, diagnostic: "retry exhausted", inspect: false},
		{name: "normalization error cannot satisfy status", steps: `{"id":"a","kind":"action","handler":"invoke","request":"non-JSON"}`, assertion: `{"code":"ERROR"}`, diagnostic: "normalize actual response", inspect: false},
		{name: "response mismatch cannot satisfy status", steps: `{"id":"a","kind":"action","handler":"invoke","request":"ok","expect":"wanted"}`, assertion: `{"code":"ERROR"}`, diagnostic: "response mismatch", inspect: false},
		{name: "cleanup cannot be hidden behind invocation error", steps: `{"id":"a","kind":"action","handler":"invoke","request":"error"},{"id":"b","kind":"cleanup","handler":"invoke","request":"cleanup"}`, assertion: `{"code":"ERROR"}`, diagnostic: "cleanup", inspect: false},
	}
	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			codec := NewMockStatusCodec(ctrl)
			codec.EXPECT().Success().Return("OK")
			codec.EXPECT().Parse(gomock.Any()).AnyTimes().DoAndReturn(func(s string) (string, error) { return s, nil })
			inspector := NewMockErrorInspector(ctrl)
			invocation := errors.New("raw error")
			if tc.inspect {
				inspector.EXPECT().FromError(invocation).Return("ERROR", "expected", true)
			}
			registry := NewMapRegistry(map[string]Handler[any]{"invoke": JSONHandler(func(ctx context.Context, _ any, req string) (any, error) {
				switch req {
				case "deadline":
					<-ctx.Done()
					return nil, ctx.Err()
				case "cleanup":
					return nil, errors.New("cleanup failed")
				case "non-JSON":
					return make(chan int), nil
				case "ok":
					return "not wanted", nil
				default:
					return nil, invocation
				}
			})})
			cases, err := LoadCases(v2Fixture(`{"name":"provenance","steps":[`+tc.steps+`],"assert":`+tc.assertion+`}`), ".", registry, WithStatusCodec(codec))
			require.NoError(t, err)
			f := newMockHarnessFactory(ctrl)
			f.EXPECT().NewCaseHarness(gomock.Any(), struct{}{}).Return(nil)

			// Act
			err = runCase(t.Context(), t, cases[0], f, inspector, defaultRunCasesConfig())

			// Assert
			require.ErrorContains(t, err, tc.diagnostic)
		})
	}
}

// pendingDeadlineContext exposes a deadline without publishing its cancellation.
type pendingDeadlineContext struct {
	context.Context
	deadline time.Time
}

// pendingDeadlineContextCheck verifies the test context implements context.Context.
var _ context.Context = pendingDeadlineContext{}

// Deadline reports when the simulated I/O budget expires.
func (ctx pendingDeadlineContext) Deadline() (time.Time, bool) { return ctx.deadline, true }

// TestV2AwaitUnpublishedDeadline excludes both attempts admitted late and errors returned late.
func TestV2AwaitUnpublishedDeadline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		budget time.Duration
		calls  int
	}{
		{name: "expired before invocation", budget: 0, calls: 0},
		{name: "expires during invocation", budget: time.Millisecond, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				ctx := pendingDeadlineContext{Context: t.Context(), deadline: time.Now().Add(tc.budget)}
				calls := 0
				registry := NewMapRegistry(map[string]Handler[any]{
					"poll": JSONHandler(func(context.Context, any, struct{}) (any, error) {
						calls++
						time.Sleep(time.Millisecond)
						return nil, context.DeadlineExceeded
					}),
				})
				fixture := v2Fixture(`{"name":"pending timer","steps":[
					{"id":"poll","kind":"await","handler":"poll","request":{},"retry":{"timeout_ms":10,"interval_ms":1},
					 "expect_error":{"code":"DeadlineExceeded"}}]}`)
				codec := NewMockStatusCodec(gomock.NewController(t))
				codec.EXPECT().Success().Return("OK")
				codec.EXPECT().Parse("DeadlineExceeded").Return("DeadlineExceeded", nil)
				cases, err := LoadCases(fixture, ".", registry, WithStatusCodec(codec))
				require.NoError(t, err)
				inspector := NewMockErrorInspector(gomock.NewController(t))

				// Act
				err = runCase(ctx, t, cases[0], newMockHarnessFactoryForV2(t), inspector, defaultRunCasesConfig())

				// Assert
				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.ErrorContains(t, err, "retry exhausted")
				require.Equal(t, tc.calls, calls)
			})
		})
	}
}

// TestV2AwaitLateResponse rejects a matching response from an expired attempt.
func TestV2AwaitLateResponse(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		calls := 0
		registry := NewMapRegistry(map[string]Handler[any]{
			"poll": JSONHandler(func(ctx context.Context, _ any, _ struct{}) (bool, error) {
				calls++
				<-ctx.Done()
				return true, nil
			}),
		})
		fixture := v2Fixture(`{"name":"late","steps":[
			{"id":"poll","kind":"await","handler":"poll","request":{},"expect":true,
			 "retry":{"timeout_ms":2,"interval_ms":1}}]}`)

		// Act
		err := runV2Fixture(t, fixture, registry, AlwaysOKStatus(), nil, defaultRunCasesConfig())

		// Assert
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.ErrorContains(t, err, "retry exhausted")
		require.NotContains(t, err.Error(), "last_response=")
		require.Equal(t, 1, calls)
	})
}

// TestV2HandlerDefaults exercises typed adaptation, status parsing and the no-op lifecycle.
func TestV2HandlerDefaults(t *testing.T) {
	t.Parallel()
	// Arrange
	type request struct {
		N int64 `json:"n"`
	}
	fn := func(c int64, _ context.Context, r request) (int64, error) { return c + r.N, nil }

	// Act
	handler := BindComponent(func(c *int64) int64 { return *c }, fn)
	status, statusErr := AlwaysOKStatus().Parse("OK")
	_, setupErr := NoopLifecycle().SetupSuite(t)

	// Assert
	require.NotNil(t, handler)
	require.NoError(t, statusErr)
	require.Equal(t, "OK", status)
	_, otherStatus := AlwaysOKStatus().Parse("ERROR")
	require.Error(t, otherStatus)
	code, message, recognized := AlwaysOKStatus().FromError(errors.New("unexpected invocation"))
	require.Empty(t, code)
	require.Empty(t, message)
	require.False(t, recognized)
	require.NoError(t, setupErr)
	req, err := handler.DecodeRequest(jsontext.Value(`{"n":9007199254740993}`))
	require.NoError(t, err)
	var bias int64 = 1
	resp, err := handler.Invoke(t.Context(), &bias, req)
	require.NoError(t, err)
	got, err := handler.NormalizeResponse(resp)
	require.NoError(t, err)
	require.Equal(t, JSONNumber("9007199254740994"), got)
}

// TestV2LosslessTemplatedRequest checks exact numbers across template substitution and typed invocation.
func TestV2LosslessTemplatedRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, expectedID string
		matches          bool
	}{
		{name: "original ID", expectedID: "9007199254740993", matches: true},
		{name: "adjacent ID", expectedID: "9007199254740992", matches: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			var received map[string]any
			registry := NewMapRegistry(map[string]Handler[any]{
				"seed": JSONHandler(func(context.Context, any, struct{}) (int64, error) { return 9007199254740993, nil }),
				"echo": JSONHandler(func(_ context.Context, _ any, request map[string]any) (map[string]any, error) {
					received = request
					return request, nil
				}),
			})
			fixture := v2Fixture(`{"name":"lossless ID","steps":[
				{"id":"seed","kind":"prepare","handler":"seed","request":{}},
				{"id":"echo","kind":"action","handler":"echo","request":{"id":"{{steps.seed.response}}","value":1.00},
				 "expect_mode":"partial","expect":{"id":` + tc.expectedID + `}}]}`)

			// Act
			err := runV2Fixture(t, fixture, registry, AlwaysOKStatus(), nil, defaultRunCasesConfig())

			// Assert
			if tc.matches {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "response partial mismatch")
			}
			require.Equal(t, map[string]any{"id": JSONNumber("9007199254740993"), "value": JSONNumber("1.00")}, received)
		})
	}
}

// TestV2DateExpectationMatrix exercises all six paths against a custom date codec.
func TestV2DateExpectationMatrix(t *testing.T) {
	t.Parallel()
	// Arrange
	checks := []struct {
		name, mode, response      string
		loadDecodes, totalDecodes int
	}{
		{name: "static exact", mode: "exact", response: `"2026-04-03"`, loadDecodes: 2, totalDecodes: 2},
		{name: "static exact matcher", mode: "exact", response: `{"$matches":"^2026-"}`, loadDecodes: 0, totalDecodes: 2},
		{name: "templated exact", mode: "exact", response: `"{{steps.seed.response}}"`, loadDecodes: 0, totalDecodes: 2},
		{name: "templated exact matcher", mode: "exact", response: `{"$matches":"^{{steps.seed.response}}$"}`, loadDecodes: 0, totalDecodes: 2},
		{name: "static partial", mode: "partial", response: `{"$contains":"04-03"}`, loadDecodes: 0, totalDecodes: 0},
		{name: "templated partial", mode: "partial", response: `"{{steps.seed.response}}"`, loadDecodes: 0, totalDecodes: 0},
	}
	const dateText = "2026-04-03"
	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			dateHandler := NewMockHandler[any](ctrl)
			dateHandler.EXPECT().DecodeRequest(gomock.Any()).Return(nil, nil)
			date := time.Date(2026, time.April, 3, 0, 0, 0, 0, time.UTC)
			dateHandler.EXPECT().Invoke(gomock.Any(), gomock.Any(), nil).Return(date, nil)
			dateHandler.EXPECT().NormalizeResponse(date).Times(1+tc.totalDecodes).Return(dateText, nil)
			decodes := 0
			dateHandler.EXPECT().DecodeExpectedResponse(gomock.Any()).Times(tc.totalDecodes).DoAndReturn(
				func(raw jsontext.Value) (any, error) {
					decodes++
					var input string
					if err := DecodeStrictJSON(raw, &input); err != nil {
						return nil, err
					}
					return time.Parse(time.DateOnly, input)
				})
			registry := NewMapRegistry(map[string]Handler[any]{
				"date": dateHandler,
				"seed": JSONHandler(func(context.Context, any, struct{}) (string, error) { return dateText, nil }),
			})
			fixture := v2Fixture(`{"name":"date","steps":[
				{"id":"seed","kind":"prepare","handler":"seed","request":{}},
				{"id":"actual","kind":"action","handler":"date","request":null,"expect_mode":"` + tc.mode + `","expect":` + tc.response + `}
			],"assert":{"code":"OK","response_mode":"` + tc.mode + `","response":` + tc.response + `}}`)

			// Act
			cases, err := LoadCases(fixture, ".", registry)
			require.NoError(t, err)
			require.Equal(t, tc.loadDecodes, decodes)
			RunCases(t, cases, NoopLifecycle(), newV2Harness(t))

			// Assert
			require.Equal(t, tc.totalDecodes, decodes)
		})
	}
}

// TestV2ExactNullIntent checks static and templated nulls against a decoder that returns int zero.
func TestV2ExactNullIntent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, want string
		actual     any
		matches    bool
	}{
		{name: "static null matches null", want: `null`, actual: nil, matches: true},
		{name: "static null rejects zero", want: `null`, actual: 0, matches: false},
		{name: "templated null matches null", want: `"{{steps.seed.response}}"`, actual: nil, matches: true},
		{name: "templated null rejects zero", want: `"{{steps.seed.response}}"`, actual: 0, matches: false},
		{name: "literal zero matches zero", want: `0`, actual: 0, matches: true},
	} {
		for _, target := range []string{"step", "case"} {
			t.Run(tc.name+"/"+target, func(t *testing.T) {
				t.Parallel()
				// Arrange
				handler := NewMockHandler[any](gomock.NewController(t))
				handler.EXPECT().DecodeRequest(gomock.Any()).Return(nil, nil)
				handler.EXPECT().DecodeExpectedResponse(gomock.Any()).DoAndReturn(func(raw jsontext.Value) (any, error) {
					var value int
					err := DecodeStrictJSON(raw, &value)
					return value, err
				})
				handler.EXPECT().Invoke(gomock.Any(), nil, nil).Return(tc.actual, nil)
				handler.EXPECT().NormalizeResponse(gomock.Any()).Times(2).DoAndReturn(identityResponse)
				registry := NewMapRegistry(map[string]Handler[any]{
					"seed":  JSONHandler(func(_ context.Context, _ any, request any) (any, error) { return request, nil }),
					"typed": handler,
				})
				fixture := `{"name":"exact null","steps":[
					{"id":"seed","kind":"prepare","handler":"seed","request":null},
					{"id":"actual","kind":"action","handler":"typed","request":{}`
				if target == "step" {
					fixture += `,"expect":` + tc.want + `}]}`
				} else {
					fixture += `}],"assert":{"code":"OK","response":` + tc.want + `}}`
				}

				// Act
				err := runV2Fixture(t, v2Fixture(fixture), registry, AlwaysOKStatus(), nil, defaultRunCasesConfig())

				// Assert
				if tc.matches {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, "response mismatch")
				}
			})
		}
	}
}

// TestV2ExactResponseSources keeps opaque direct expectations handler-owned and recognizes JSON matchers.
func TestV2ExactResponseSources(t *testing.T) {
	t.Parallel()
	type opaqueResponse struct {
		ID       string
		Observer func()
	}
	type alternateView struct {
		Marker bool `json:"$present"`
	}
	const fixture = `{"name":"exact sources","steps":[{"id":"actual","kind":"action","handler":"typed","request":{}}],` +
		`"assert":{"code":"OK","response":{"id":"trace-1"}}}`
	for _, source := range []string{"loaded", "opaque", "alternate JSON view", "matcher tree"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			// Arrange
			handler := NewMockHandler[any](gomock.NewController(t))
			actual := opaqueResponse{ID: "trace-1", Observer: func() {}}
			handler.EXPECT().DecodeRequest(gomock.Any()).Return(nil, nil)
			decode := handler.EXPECT().DecodeExpectedResponse(jsontext.Value(`{"id":"trace-1"}`)).Return(actual, nil)
			if source == "matcher tree" {
				decode.Times(2)
			}
			handler.EXPECT().Invoke(gomock.Any(), nil, nil).Return(actual, nil)
			handler.EXPECT().NormalizeResponse(gomock.Any()).Times(2).DoAndReturn(func(value any) (any, error) {
				switch typed := value.(type) {
				case opaqueResponse:
					return map[string]any{"id": typed.ID}, nil
				case alternateView:
					return map[string]any{"id": "trace-1"}, nil
				default:
					return nil, fmt.Errorf("unexpected typed response %T", value)
				}
			})
			cases, err := LoadCases(v2Fixture(fixture), ".", NewMapRegistry(map[string]Handler[any]{"typed": handler}))
			require.NoError(t, err)
			if source != "loaded" {
				var response any
				switch source {
				case "opaque":
					response = actual
				case "alternate JSON view":
					response = alternateView{Marker: true}
				case "matcher tree":
					response = map[string]any{"id": map[string]any{"$matches": `^trace-\d+$`}}
				}
				cases[0].Assert = Assert{Code: cases[0].SuccessCode, Response: response,
					MessageContains: "", ResponseFromStep: "", ResponseMode: MatchModeExact}
			}

			// Act
			err = runCase(t.Context(), t, cases[0], newMockHarnessFactoryForV2(t), nil, defaultRunCasesConfig())

			// Assert
			require.NoError(t, err)
		})
	}
}

// TestV2InjectedMatcherLiteral rejects a mismatch which a promoted $present would accept.
func TestV2InjectedMatcherLiteral(t *testing.T) {
	t.Parallel()
	const expected = `{"x":"{{steps.seed.response}}"}`
	for _, tc := range []struct{ name, tail string }{
		{name: "partial step", tail: `,"expect_mode":"partial","expect":` + expected + `}]}`},
		{name: "exact step", tail: `,"expect_mode":"exact","expect":` + expected + `}]}`},
		{name: "exact final", tail: `}],"assert":{"code":"OK","response_mode":"exact","response":` + expected + `}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			registry := NewMapRegistry(map[string]Handler[any]{"echo": JSONHandler(
				func(_ context.Context, _ any, req jsontext.Value) (jsontext.Value, error) { return req, nil },
			)})
			fixture := v2Fixture(`{"name":"literal","steps":[
				{"id":"seed","kind":"prepare","handler":"echo","request":{"$present":true}},
				{"id":"actual","kind":"action","handler":"echo","request":{"x":false}` + tc.tail)

			// Act
			err := runV2Fixture(t, fixture, registry, AlwaysOKStatus(), AlwaysOKStatus(), defaultRunCasesConfig())

			// Assert
			require.ErrorContains(t, err, "mismatch")
		})
	}
}

// TestV2AwaitExpectationDiagnostics verifies readiness retries and keeps the last
// normalized mismatch when a subsequent invocation fails.
func TestV2AwaitExpectationDiagnostics(t *testing.T) {
	t.Parallel()
	for _, ready := range []bool{false, true} {
		t.Run(fmt.Sprint(ready), func(t *testing.T) {
			t.Parallel()
			// Arrange
			attempts := 0
			registry := NewMapRegistry(map[string]Handler[any]{"poll": JSONHandler(
				func(context.Context, any, struct{}) (map[string]string, error) {
					attempts++
					if attempts == 2 {
						return nil, errors.New("temporarily unavailable")
					}
					state := "pending"
					if attempts == 3 && ready {
						state = "ready"
					}
					return map[string]string{"state": state}, nil
				},
			)})
			maxAttempts := 2
			if ready {
				maxAttempts = 3
			}
			fixture := v2Fixture(fmt.Sprintf(`{"name":"await","steps":[
				{"id":"poll","kind":"await","handler":"poll","request":{},"expect":{"state":"ready"},
				 "retry":{"timeout_ms":500,"interval_ms":1,"max_attempts":%d}}
			]}`, maxAttempts))

			// Act
			err := runV2Fixture(t, fixture, registry, AlwaysOKStatus(), AlwaysOKStatus(), defaultRunCasesConfig())

			// Assert
			require.Equal(t, maxAttempts, attempts)
			if ready {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "temporarily unavailable")
			require.ErrorContains(t, err, `"state": "pending"`)
			require.ErrorContains(t, err, `"state": "ready"`)
		})
	}
}

// TestV2AwaitErrorExpectation verifies retries across nil and mismatched raw errors.
func TestV2AwaitErrorExpectation(t *testing.T) {
	t.Parallel()
	// Arrange
	ctrl := gomock.NewController(t)
	errOther, errWanted := errors.New("other"), errors.New("wanted")
	inspector := NewMockErrorInspector(ctrl)
	gomock.InOrder(inspector.EXPECT().FromError(errOther).Return("Other", "other", true),
		inspector.EXPECT().FromError(errWanted).Return(testStatusFailed, "match wanted", true))
	attempts := 0
	registry := NewMapRegistry(map[string]Handler[any]{"poll": JSONHandler(
		func(context.Context, any, struct{}) (string, error) {
			attempts++
			switch attempts {
			case 1:
				return "pending", nil
			case 2:
				return "", errOther
			default:
				return "", errWanted
			}
		},
	), "verify": JSONHandler(func(context.Context, any, struct{}) (bool, error) { return attempts == 3, nil })})
	fixture := v2Fixture(`{"name":"error await","steps":[
		{"id":"poll","kind":"await","handler":"poll","request":{},"expect_error":{"code":"ERROR","message_contains":"wanted"},
		 "retry":{"timeout_ms":500,"interval_ms":1,"max_attempts":3}},
		{"id":"verify","kind":"verify","handler":"verify","request":{},"expect":true}
	]}`)

	// Act
	err := runV2Fixture(t, fixture, registry, newMockStatusCodec(t, ctrl), inspector, defaultRunCasesConfig())

	// Assert
	require.NoError(t, err)
	require.Equal(t, 3, attempts)
}

// TestV2AwaitBeyondBackoffDefault verifies that only the fixture's retry budget applies.
func TestV2AwaitBeyondBackoffDefault(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		start := time.Now()
		registry := NewMapRegistry(map[string]Handler[any]{"poll": JSONHandler(
			func(context.Context, any, struct{}) (bool, error) { return time.Since(start) >= 16*time.Minute, nil },
		)})
		fixture := v2Fixture(`{"name":"long await","steps":[
			{"id":"poll","kind":"await","handler":"poll","request":{},"expect":true,
			 "retry":{"timeout_ms":1020000,"interval_ms":960000}}
		]}`)

		// Act
		err := runV2Fixture(t, fixture, registry, AlwaysOKStatus(), AlwaysOKStatus(), defaultRunCasesConfig())

		// Assert
		require.NoError(t, err)
		require.Equal(t, 16*time.Minute, time.Since(start))
	})
}

// TestV2TemplateOutputSnapshot checks typed, inline, and escaped substitutions
// without re-scanning inserted data or aliasing a handler's stored result.
func TestV2TemplateOutputSnapshot(t *testing.T) {
	t.Parallel()
	// Arrange
	data := map[string]any{"word": "{{steps.never.response}}", "number": JSONNumber("1.00"), "null": nil, "array": []any{true}}
	registry := NewMapRegistry(map[string]Handler[any]{
		"seed": JSONHandler(func(context.Context, any, struct{}) (map[string]any, error) { return data, nil }),
		"mutate": JSONHandler(func(context.Context, any, struct{}) (bool, error) {
			data["number"] = JSONNumber("2.00")
			return true, nil
		}),
		"echo": JSONHandler(func(_ context.Context, _ any, req jsontext.Value) (jsontext.Value, error) { return req, nil }),
	})
	fixture := v2Fixture(`{"name":"snapshot","steps":[
		{"id":"seed","kind":"prepare","handler":"seed","request":{}},
		{"id":"mutate","kind":"prepare","handler":"mutate","request":{}},
		{"id":"result","kind":"action","handler":"echo","request":{
			"word":"{{steps.seed.response.word}}", "adjacent":"{{steps.seed.response.number}}{{steps.seed.response.array.0}}",
			"null":" {{steps.seed.response.null}} ", "array":"{{steps.seed.response.array}}"
		},"expect":{"word":"\\{\\{steps.never.response}}","adjacent":"1.00true","null":null,"array":[true]}}
	]}`)

	// Act
	err := runV2Fixture(t, fixture, registry, AlwaysOKStatus(), AlwaysOKStatus(), defaultRunCasesConfig())

	// Assert
	require.NoError(t, err)
}

// TestV2InvalidRequestInterpolation rejects malformed references and embedded nonscalars before invocation.
func TestV2InvalidRequestInterpolation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, token, diagnostic string
		seed                    any
		malformed               bool
	}{
		{name: "unclosed", token: "{{steps.seed.response", diagnostic: "unclosed or nested step template", seed: nil, malformed: true},
		{name: "nested reference", token: "{{steps.{{steps.seed.response}}", diagnostic: "unclosed or nested step template", seed: nil, malformed: true},
		{name: "embedded null", token: "{{steps.seed.response}}", diagnostic: "interpolation requires", seed: nil, malformed: false},
		{name: "embedded object", token: "{{steps.seed.response}}", diagnostic: "interpolation requires", seed: map[string]any{}, malformed: false},
		{name: "embedded array", token: "{{steps.seed.response}}", diagnostic: "interpolation requires", seed: []any{}, malformed: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			registry := NewMapRegistry(map[string]Handler[any]{
				"seed":  JSONHandler(func(context.Context, any, struct{}) (any, error) { return tc.seed, nil }),
				"never": NewMockHandler[any](gomock.NewController(t)),
			})
			fixture := v2Fixture(`{"name":"invalid template","steps":[
				{"id":"seed","kind":"prepare","handler":"seed","request":{}},
				{"id":"use","kind":"action","handler":"never","request":"prefix-` + tc.token + `","expect_mode":"partial","expect":null}]}`)

			// Act
			cases, err := LoadCases(fixture, ".", registry)
			if !tc.malformed {
				require.NoError(t, err)
				err = runCase(t.Context(), t, cases[0], newMockHarnessFactoryForV2(t), nil, defaultRunCasesConfig())
			}

			// Assert
			require.ErrorContains(t, err, tc.diagnostic)
		})
	}
}

// TestV2InvalidAwaitMatcher verifies that invalid interpolated regex syntax is not retried.
func TestV2InvalidAwaitMatcher(t *testing.T) {
	t.Parallel()
	// Arrange
	ctrl := gomock.NewController(t)
	poll := NewMockHandler[any](ctrl)
	poll.EXPECT().DecodeRequest(gomock.Any()).Return(nil, nil)
	registry := NewMapRegistry(map[string]Handler[any]{"poll": poll,
		"seed": JSONHandler(func(context.Context, any, struct{}) (string, error) { return "[", nil }),
	})
	fixture := v2Fixture(`{"name":"invalid matcher","steps":[
		{"id":"a","kind":"prepare","handler":"seed","request":{}},
		{"id":"b","kind":"await","handler":"poll","request":{},"expect":{"$matches":"{{steps.a.response}}"},
		 "retry":{"timeout_ms":100,"interval_ms":1,"max_attempts":3}}
	]}`)

	// Act
	err := runV2Fixture(t, fixture, registry, AlwaysOKStatus(), AlwaysOKStatus(), defaultRunCasesConfig())

	// Assert
	require.ErrorContains(t, err, "invalid $matches matcher")
	require.NotContains(t, err.Error(), "retry exhausted")
}

// TestV2ErrorStepsCannotBeResponseTargets rejects explicit references to outputless error steps.
func TestV2ErrorStepsCannotBeResponseTargets(t *testing.T) {
	t.Parallel()
	// Arrange
	registry := NewMapRegistry(map[string]Handler[any]{"run": JSONHandler(func(context.Context, any, struct{}) (bool, error) { return true, nil })})
	fixture := v2Fixture(`{"name":"target","steps":[
		{"id":"bad","kind":"action","handler":"run","request":{},"expect_error":{"code":"ERROR"}}
	],"assert":{"code":"OK","response_from_step":"bad","response":null}}`)
	codec := newMockStatusCodec(t, gomock.NewController(t))

	// Act
	_, err := LoadCases(fixture, ".", registry, WithStatusCodec(codec))

	// Assert
	require.ErrorContains(t, err, "points to an expect_error step")
}

// TestV2DumpOutputless checks fallback and a clear failure for a case without any output.
func TestV2DumpOutputless(t *testing.T) {
	t.Setenv(responseDumpEnvVar, "dump")
	// Arrange
	ctrl := gomock.NewController(t)
	codec := newMockStatusCodec(t, ctrl)
	rawErr := errors.New("fail as expected")
	inspector := NewMockErrorInspector(ctrl)
	inspector.EXPECT().FromError(rawErr).Times(2).Return(testStatusFailed, "expected", true)
	registry := NewMapRegistry(map[string]Handler[any]{
		"fail": JSONHandler(func(context.Context, any, struct{}) (struct{}, error) { return struct{}{}, rawErr }),
		"emit": JSONHandler(func(context.Context, any, struct{}) (jsontext.Value, error) {
			return jsontext.Value(`{"z":true,"id":9007199254740993}`), nil
		}),
	})
	const errorStep = `{"id":"act","kind":"action","handler":"fail","request":{},"expect_error":{"code":"ERROR"}}`
	const verifyStep = `{"id":"verify","kind":"verify","handler":"emit","request":{}}`
	config := applyRunCasesOptions(nil)

	// Act
	without := runV2Fixture(t, v2Fixture(`{"name":"dump","steps":[`+errorStep+`]}`), registry, codec, inspector, config)
	with := runV2Fixture(t, v2Fixture(`{"name":"dump","steps":[`+errorStep+`,`+verifyStep+`]}`), registry, codec, inspector, config)

	// Assert
	require.ErrorContains(t, without, "no output-producing step")
	require.Equal(t, "{\n  \"id\": 9007199254740993,\n  \"z\": true\n}", extractResponseDumpJSON(t, with.Error()))
}

// runV2Fixture loads and executes an in-process fixture while returning diagnostics to the test.
func runV2Fixture(t *testing.T, fixture fstest.MapFS, registry HandlerRegistry[any], codec StatusCodec,
	inspector ErrorInspector, config runCasesConfig,
) error {
	t.Helper()
	cases, err := LoadCases(fixture, ".", registry, WithStatusCodec(codec))
	require.NoError(t, err)
	return runCase(t.Context(), t, cases[0], newMockHarnessFactoryForV2(t), inspector, config)
}

// newMockHarnessFactoryForV2 adapts a single suite harness creation for direct case execution.
func newMockHarnessFactoryForV2(t *testing.T) testHarnessFactory {
	t.Helper()
	return testHarnessFactory{MockSuiteCaseHarnessFactory: newV2Harness(t)}
}

// newV2Harness expects exactly one case harness to be created.
func newV2Harness(t *testing.T) *MockSuiteCaseHarnessFactory[struct{}, any] {
	t.Helper()
	factory := NewMockSuiteCaseHarnessFactory[struct{}, any](gomock.NewController(t))
	factory.EXPECT().NewCaseHarness(gomock.Any(), struct{}{}).Return(nil)
	return factory
}
