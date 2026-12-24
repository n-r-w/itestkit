package httpkitexample

import (
	"fmt"

	"github.com/n-r-w/itestkit/v2"
	"github.com/n-r-w/itestkit/v2/httpkit"
)

// xlsxResponseBodyType selects report summary normalization for XLSX-like responses.
const xlsxResponseBodyType = "xlsx"

// reportBodyConfig is the JSONC response_body contract used by report cases.
type reportBodyConfig struct {
	// Type selects the response body format to summarize.
	Type string `json:"type"`
	// Sheet names the worksheet included in the report summary.
	Sheet string `json:"sheet"`
	// HeaderRow is the row number for the worksheet's column headers.
	HeaderRow int `json:"header_row"`
}

// reportBodyNormalizer converts binary report bytes into a stable JSON-safe summary.
type reportBodyNormalizer struct{}

// compileTimeReportBodyNormalizerCheck verifies the implementation of httpkit.BodyNormalizer.
var _ httpkit.BodyNormalizer = reportBodyNormalizer{}

// NormalizeHTTPBody handles report response bodies declared with response_body.type=xlsx.
func (reportBodyNormalizer) NormalizeHTTPBody(
	ctx httpkit.BodyNormalizationContext,
) (body any, handled bool, err error) {
	if len(ctx.Request.ResponseBody) == 0 {
		return nil, false, nil
	}

	config := reportBodyConfig{Type: "", Sheet: "", HeaderRow: 0}
	decodeErr := itestkit.DecodeStrictJSON(ctx.Request.ResponseBody, &config)
	if decodeErr != nil {
		return nil, false, fmt.Errorf("decode report response_body: %w", decodeErr)
	}
	if config.Type != xlsxResponseBodyType {
		return nil, false, nil
	}

	return map[string]any{
		"type":         config.Type,
		"sheet":        config.Sheet,
		"header_row":   float64(config.HeaderRow),
		"content_type": ctx.Response.Header.Get(contentTypeHeader),
		"byte_size":    float64(len(ctx.Body)),
	}, true, nil
}

// newRegistry exposes in-process calls and opts the live report into wire capture.
func newRegistry() (itestkit.MapRegistry[*harness], error) {
	return httpkit.NewRegistry[*harness](
		map[string]itestkit.Handler[*harness]{
			"CallLiveHTTP": httpkit.NewCallHandler[*harness](
				httpkit.WithLiveTransport(), httpkit.WithCaptureMediaType(),
				httpkit.WithBodyNormalizer(reportBodyNormalizer{}),
			),
		},
		httpkit.WithInProcessTransport(),
		httpkit.WithBaseURL("http://api.example.test"),
		httpkit.WithBodyNormalizer(reportBodyNormalizer{}),
	)
}
