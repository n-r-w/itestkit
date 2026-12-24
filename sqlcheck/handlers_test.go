package sqlcheck_test

import (
	"context"
	"database/sql/driver"
	"encoding/json/jsontext"
	"math"
	"testing"
	"time"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/sqlcheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runHandler invokes a registered preset without changing its raw response.
func runHandler[C any](t *testing.T, name string, harness C, raw string) (itestkit.Handler[C], any, error) {
	t.Helper()
	h, err := sqlcheck.NewRegistry[C]().Resolve(name)
	require.NoError(t, err)
	req, err := h.DecodeRequest(jsontext.Value(raw))
	if err != nil {
		return h, nil, err
	}
	out, err := h.Invoke(t.Context(), harness, req)
	return h, out, err
}

// checkResponse compares actual handler output against one JSON expectation.
func checkResponse[C any](t *testing.T, h itestkit.Handler[C], response any, want string) {
	t.Helper()
	got, err := h.NormalizeResponse(response)
	require.NoError(t, err)
	expected, err := h.DecodeExpectedResponse(jsontext.Value(want))
	require.NoError(t, err)
	require.NoError(t, itestkit.MatchExpectedJSON(expected, got, itestkit.MatchModeExact))
}

// TestExecSQL binds lossless positional types and reports supported counts, including true zero.
func TestExecSQL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		result driver.Result
		want   string
	}{
		{name: "count", result: driver.RowsAffected(3), want: `{"rows_affected":3}`},
		{name: "zero", result: driver.RowsAffected(0), want: `{"rows_affected":0}`},
		{name: "unsupported", result: driver.ResultNoRows, want: `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			var bound []driver.NamedValue
			var statement string
			harness := openHarness(t, &scriptedConn{exec: func(_ context.Context, sql string, args []driver.NamedValue) (driver.Result, error) {
				statement, bound = sql, args
				return tc.result, nil
			}, query: nil})

			// Act
			h, out, err := runHandler(t, "ExecSQL", harness,
				`{"sql":"fixture statement","args":[9007199254740993,1.25,2.5e-2,true,"Ada",null,9007199254740993e0,-9223372036854775808]}`)

			// Assert
			require.NoError(t, err)
			want := []driver.Value{int64(9007199254740993), 1.25, 0.025, true, "Ada", nil, int64(9007199254740993), int64(math.MinInt64)}
			assert.Equal(t, "fixture statement", statement)
			require.Len(t, bound, len(want))
			for i, arg := range bound {
				assert.Equal(t, driver.NamedValue{Name: "", Ordinal: i + 1, Value: want[i]}, arg)
			}
			checkResponse(t, h, out, tc.want)
		})
	}
}

// TestInvalidRequests rejects fixture errors during decoding, before invocation.
func TestInvalidRequests(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, handler, raw, diagnostic string }{
		{name: "missing SQL", handler: "ExecSQL", raw: `{}`, diagnostic: "sql"},
		{name: "null SQL", handler: "QuerySQL", raw: `{"sql":null}`, diagnostic: "sql"},
		{name: "blank SQL", handler: "ExecSQL", raw: `{"sql":" \t"}`, diagnostic: "sql"},
		{name: "null exec args", handler: "ExecSQL", raw: `{"sql":"x","args":null}`, diagnostic: "args"},
		{name: "null query args", handler: "QuerySQL", raw: `{"sql":"x","args":null}`, diagnostic: "args"},
		{name: "object arg", handler: "ExecSQL", raw: `{"sql":"x","args":[{}]}`, diagnostic: "args[0]"},
		{name: "array arg", handler: "QuerySQL", raw: `{"sql":"x","args":[[]]}`, diagnostic: "args[0]"},
		{name: "integer overflow", handler: "ExecSQL", raw: `{"sql":"x","args":[9223372036854775808]}`, diagnostic: "args[0]"},
		{name: "integer underflow", handler: "ExecSQL", raw: `{"sql":"x","args":[-9223372036854775809]}`, diagnostic: "args[0]"},
		{name: "exponent overflow", handler: "QuerySQL", raw: `{"sql":"x","args":[1e400]}`, diagnostic: "args[0]"},
		{name: "float underflow", handler: "QuerySQL", raw: `{"sql":"x","args":[1e-400]}`, diagnostic: "args[0]"},
		{name: "not positional", handler: "ExecSQL", raw: `{"sql":"x","args":"no"}`, diagnostic: "args"},
		{name: "unknown request field", handler: "QuerySQL", raw: `{"sql":"x","other":1}`, diagnostic: "other"},
		{name: "unknown format", handler: "QuerySQL", raw: `{"sql":"x","format":"matrix"}`, diagnostic: "matrix"},
		{name: "empty format", handler: "QuerySQL", raw: `{"sql":"x","format":""}`, diagnostic: "format"},
		{name: "null format", handler: "QuerySQL", raw: `{"sql":"x","format":null}`, diagnostic: "format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			h, err := sqlcheck.NewRegistry[sqlcheck.StaticDB]().Resolve(tc.handler)
			require.NoError(t, err)

			// Act
			_, err = h.DecodeRequest(jsontext.Value(tc.raw))

			// Assert
			require.ErrorContains(t, err, tc.diagnostic)
		})
	}
}

// TestSQLArgumentLists binds omitted and empty arrays as zero arguments and preserves null elements.
func TestSQLArgumentLists(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, field string
		want        []driver.NamedValue
	}{
		{name: "omitted", field: "", want: nil},
		{name: "empty", field: `,"args":[]`, want: nil},
		{name: "null element", field: `,"args":[null]`, want: []driver.NamedValue{{Name: "", Ordinal: 1, Value: nil}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			var execArgs, queryArgs []driver.NamedValue
			h := openHarness(t, &scriptedConn{
				exec: func(_ context.Context, _ string, args []driver.NamedValue) (driver.Result, error) {
					execArgs = args
					return driver.RowsAffected(0), nil
				},
				query: func(_ context.Context, _ string, args []driver.NamedValue) (driver.Rows, error) {
					queryArgs = args
					return &resultRows{columns: []string{"x"}, data: nil, nextErr: nil, close: nil}, nil
				},
			})

			// Act
			fixture := `{"sql":"fixture statement"` + tc.field + `}`
			_, _, execErr := runHandler(t, "ExecSQL", h, fixture)
			_, _, queryErr := runHandler(t, "QuerySQL", h, fixture)

			// Assert
			require.NoError(t, execErr)
			require.NoError(t, queryErr)
			assert.Len(t, execArgs, len(tc.want))
			assert.Len(t, queryArgs, len(tc.want))
			if len(tc.want) != 0 {
				assert.Equal(t, tc.want, execArgs)
				assert.Equal(t, tc.want, queryArgs)
			}
		})
	}
}

// TestQuerySQL projects deterministic driver values and enforces each result shape.
func TestQuerySQL(t *testing.T) {
	t.Parallel()
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.FixedZone("local", 2*60*60))
	for _, tc := range []struct {
		name, format         string
		columns              []string
		data                 [][]driver.Value
		want, wantDiagnostic string
	}{
		{name: "default rows", format: "", columns: []string{"nil", "time", "bytes", "decimal", "id", "float", "flag"},
			data: [][]driver.Value{{nil, stamp, []byte("café"), "1.2300", int64(9007199254740993), 1.25, false}},
			want: `{"rows":[{"nil":null,"time":"2026-01-02T03:04:05.123456789+02:00","bytes":"café","decimal":"1.2300","id":9007199254740993,"float":1.25,"flag":false}]}`, wantDiagnostic: ""},
		{name: "unsigned and single precision", format: "", columns: []string{"id", "rate"},
			data: [][]driver.Value{{uint64(9007199254740993), float32(0.1)}},
			want: `{"rows":[{"id":9007199254740993,"rate":0.1}]}`, wantDiagnostic: ""},
		{name: "float32 infinity", format: "", columns: []string{"x"}, data: [][]driver.Value{{float32(math.Inf(1))}}, want: "", wantDiagnostic: "non-finite"},
		{name: "empty rows", format: `,"format":"rows"`, columns: []string{"x"}, data: nil, want: `{"rows":[]}`, wantDiagnostic: ""},
		{name: "column order", format: `,"format":"column"`, columns: []string{"x"}, data: [][]driver.Value{{int64(2)}, {nil}, {int64(1)}}, want: `{"values":[2,null,1]}`, wantDiagnostic: ""},
		{name: "empty column", format: `,"format":"column"`, columns: []string{"x"}, data: nil, want: `{"values":[]}`, wantDiagnostic: ""},
		{name: "duplicate names", format: "", columns: []string{"x", "x"}, data: nil, want: "", wantDiagnostic: "aliases"},
		{name: "multiple columns", format: `,"format":"column"`, columns: []string{"x", "y"}, data: nil, want: "", wantDiagnostic: "one column"},
		{name: "invalid bytes", format: "", columns: []string{"x"}, data: [][]driver.Value{{[]byte{0xff}}}, want: "", wantDiagnostic: "hex()"},
		{name: "NaN", format: "", columns: []string{"x"}, data: [][]driver.Value{{math.NaN()}}, want: "", wantDiagnostic: "non-finite"},
		{name: "infinity", format: "", columns: []string{"x"}, data: [][]driver.Value{{math.Inf(1)}}, want: "", wantDiagnostic: "non-finite"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange
			var bound []driver.NamedValue
			harness := openHarness(t, &scriptedConn{exec: nil, query: func(_ context.Context, _ string, args []driver.NamedValue) (driver.Rows, error) {
				bound = args
				return &resultRows{columns: tc.columns, data: tc.data, nextErr: nil, close: nil}, nil
			}})

			// Act
			const request = `{"sql":"fixture query","args":[9007199254740993]`
			h, out, err := runHandler(t, "QuerySQL", harness, request+tc.format+"}")

			// Assert
			assert.Equal(t, []driver.NamedValue{{Name: "", Ordinal: 1, Value: int64(9007199254740993)}}, bound)
			if tc.wantDiagnostic != "" {
				require.ErrorContains(t, err, tc.wantDiagnostic)
				return
			}
			require.NoError(t, err)
			checkResponse(t, h, out, tc.want)
			if tc.name == "default rows" {
				normalized, normalizeErr := h.NormalizeResponse(out)
				require.NoError(t, normalizeErr)
				row := normalized.(map[string]any)["rows"].([]any)[0].(map[string]any)
				assert.Equal(t, itestkit.JSONNumber("9007199254740993"), row["id"])
				assert.Equal(t, itestkit.JSONNumber("1.25"), row["float"])
			}
		})
	}
}
