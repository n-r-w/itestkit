package itestkit

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SourceRoot identifies a filesystem and directory containing fixtures.
type SourceRoot struct {
	// Name labels the source in duplicate-name diagnostics.
	Name   string
	Source CaseSource
	// RootDir is the directory to discover recursively.
	RootDir string
}

// LoadCasesOption configures fixture loading.
type LoadCasesOption func(*loadCasesConfig)

// loadCasesConfig holds the policies applied when loading fixture data.
type loadCasesConfig struct {
	codec StatusCodec
	// retry supplies the fallback policy for await steps.
	retry *AwaitRetry
}

// WithStatusCodec supplies the fixture's status vocabulary. A nil codec is ignored.
func WithStatusCodec(codec StatusCodec) LoadCasesOption {
	return func(cfg *loadCasesConfig) {
		if codec != nil {
			cfg.codec = codec
		}
	}
}

// WithDefaultAwaitRetry supplies a fallback for await steps without a retry block.
func WithDefaultAwaitRetry(retry AwaitRetry) LoadCasesOption {
	return func(cfg *loadCasesConfig) { cfg.retry = &retry }
}

// LoadCases loads and validates JSONC fixtures, stripping comments but not
// trailing commas. A testcalendar-wrapped source can standardize trailing commas
// with hujson before the cases reach this function.
func LoadCases[C any](source CaseSource, rootDir string, registry HandlerRegistry[C], opts ...LoadCasesOption,
) ([]Case[C], error) {
	return LoadCasesFromSources(registry, []SourceRoot{{Name: "", Source: source, RootDir: rootDir}}, opts...)
}

// LoadCasesFromSources loads the union of ordered sources, with paths sorted
// within each source. Empty sources are allowed but the union must contain a case.
func LoadCasesFromSources[C any](registry HandlerRegistry[C], sources []SourceRoot, opts ...LoadCasesOption,
) ([]Case[C], error) {
	cfg := loadCasesConfig{codec: AlwaysOKStatus(), retry: nil}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.retry != nil {
		if err := validateAwaitRetry(*cfg.retry); err != nil {
			return nil, fmt.Errorf("default await retry: %w", err)
		}
	}
	success := cfg.codec.Success()
	var cases []Case[C]
	seen := make(map[string]string)
	for index, root := range sources {
		location := root.Name
		if location == "" {
			location = strconv.Itoa(index)
		}
		loaded, err := loadSource(root, location, registry, cfg, success, seen)
		if err != nil {
			return nil, err
		}
		cases = append(cases, loaded...)
	}
	if len(cases) == 0 {
		return nil, errors.New("no JSONC test cases found")
	}
	return cases, nil
}

// loadSource validates a source and records its cases in the shared name index.
func loadSource[C any](root SourceRoot, name string, registry HandlerRegistry[C], cfg loadCasesConfig, success string,
	seen map[string]string,
) ([]Case[C], error) {
	paths, err := listCasePaths(root.Source, root.RootDir)
	if err != nil {
		return nil, fmt.Errorf("source %q: list test cases: %w", name, err)
	}
	cases := make([]Case[C], 0, len(paths))
	for _, casePath := range paths {
		location := fmt.Sprintf("source %q path %q", name, casePath)
		loaded, loadErr := loadCase(root.Source, casePath, registry, cfg, success)
		if loadErr != nil {
			return nil, fmt.Errorf("%s: %w", location, loadErr)
		}
		if previous, ok := seen[loaded.Name]; ok {
			return nil, fmt.Errorf("duplicate case name %q: %s and %s", loaded.Name, previous, location)
		}
		seen[loaded.Name] = location
		cases = append(cases, loaded)
	}
	return cases, nil
}

// listCasePaths discovers JSONC fixtures recursively in path order.
func listCasePaths(source CaseSource, root string) ([]string, error) {
	entries, err := source.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		file := path.Join(root, entry.Name())
		if entry.IsDir() {
			sub, listErr := listCasePaths(source, file)
			if listErr != nil {
				return nil, listErr
			}
			paths = append(paths, sub...)
		} else if path.Ext(file) == ".jsonc" {
			paths = append(paths, file)
		}
	}
	slices.Sort(paths)
	return paths, nil
}

// loadCase strips JSONC comments, strictly decodes the fixture and prepares its steps.
func loadCase[C any](
	source CaseSource, casePath string, registry HandlerRegistry[C], cfg loadCasesConfig, success string,
) (Case[C], error) {
	raw, err := source.ReadFile(casePath)
	if err != nil {
		return Case[C]{}, fmt.Errorf("read file: %w", err)
	}
	stripped, err := stripJSONCComments(raw)
	if err != nil {
		return Case[C]{}, fmt.Errorf("strip comments: %w", err)
	}
	var fixture caseFile
	if decodeErr := DecodeStrictJSON(stripped, &fixture); decodeErr != nil {
		return Case[C]{}, fmt.Errorf("decode case file: %w", decodeErr)
	}
	return mapCaseFile(casePath, fixture, registry, cfg, success)
}

// mapCaseFile prepares steps before resolving the case-level response target.
func mapCaseFile[C any](
	casePath string, fixture caseFile, registry HandlerRegistry[C], cfg loadCasesConfig, success string,
) (Case[C], error) {
	name := strings.TrimSpace(fixture.Name)
	if name == "" {
		return Case[C]{}, errors.New("field name is required")
	}
	if len(fixture.Steps) == 0 {
		return Case[C]{}, errors.New("field steps is required")
	}
	steps := make([]Step[C], 0, len(fixture.Steps))
	indexes := make(map[string]int, len(fixture.Steps))
	hasStepExpectation := false
	for i := range fixture.Steps {
		step, err := mapStep(&fixture.Steps[i], registry, cfg, success)
		if err != nil {
			return Case[C]{}, fmt.Errorf("steps[%d]: %w", i, err)
		}
		if _, duplicate := indexes[step.ID]; duplicate {
			return Case[C]{}, fmt.Errorf("steps[%d].id: duplicate step id %q", i, step.ID)
		}
		indexes[step.ID] = i
		steps = append(steps, step)
		hasStepExpectation = hasStepExpectation || step.expect != nil || step.expectError != nil
	}
	assertion, err := mapAssertSection(fixture.Assert, steps, indexes, hasStepExpectation, cfg.codec, success)
	if err != nil {
		return Case[C]{}, fmt.Errorf("assert: %w", err)
	}
	return Case[C]{Name: name, SourcePath: casePath, Description: fixture.Description, Labels: fixture.Labels,
		SuccessCode: success, Steps: steps, Assert: assertion}, nil
}

// mapStep prepares a handler and validates the policies for its role.
func mapStep[C any](raw *stepFile, registry HandlerRegistry[C], cfg loadCasesConfig, success string) (Step[C], error) {
	id := strings.TrimSpace(raw.ID)
	if id == "" || strings.Contains(id, ".") {
		return Step[C]{}, fmt.Errorf("step id must be nonempty and cannot contain '.': %q", id)
	}
	kind, err := parseStepKind(raw.Kind)
	if err != nil {
		return Step[C]{}, err
	}
	name := strings.TrimSpace(raw.Handler)
	if name == "" {
		return Step[C]{}, errors.New("field handler is required")
	}
	handler, err := registry.Resolve(name)
	if err != nil {
		return Step[C]{}, fmt.Errorf("unsupported handler %q; supported handlers: %s: %w",
			name, strings.Join(slices.Sorted(slices.Values(registry.Supported())), ", "), err)
	}
	if validationErr := validateHandlerStepKind(handler, kind); validationErr != nil {
		return Step[C]{}, fmt.Errorf("handler %q cannot run as %q: %w", name, kind, validationErr)
	}
	request, err := loadRequest(raw.Request, handler)
	if err != nil {
		return Step[C]{}, fmt.Errorf("request: %w", err)
	}
	retry, err := mapAwaitRetry(kind, raw.Retry, cfg.retry)
	if err != nil {
		return Step[C]{}, fmt.Errorf("retry: %w", err)
	}
	expect, mode, wantError, err := mapStepExpectations(raw, kind, handler, cfg.codec, success)
	if err != nil {
		return Step[C]{}, err
	}
	return Step[C]{ID: id, Kind: kind, HandlerName: name, Handler: handler, Request: request, Retry: retry,
		expect: expect, expectMode: mode, expectError: wantError}, nil
}

// parseStepKind validates a role before loading its policies.
func parseStepKind(raw StepKind) (StepKind, error) {
	kind := StepKind(strings.TrimSpace(string(raw)))
	switch kind {
	case StepKindPrepare, StepKindAction, StepKindPublish, StepKindAwait, StepKindVerify, StepKindCleanup:
		return kind, nil
	default:
		return "", fmt.Errorf("unsupported step kind %q; allowed kinds: prepare, action, publish, await, verify, cleanup",
			raw)
	}
}

// loadRequest compiles dynamic requests and immediately decodes static ones.
func loadRequest[C any](raw jsontext.Value, handler Handler[C]) (any, error) {
	if len(raw) == 0 {
		return nil, errors.New("field request is required")
	}
	tree, err := DecodeExpectedJSON(raw)
	if err != nil {
		return nil, err
	}
	var compiler templateCompiler
	value, err := compiler.compile(tree)
	if err != nil {
		return nil, err
	}
	if compiler.dynamic {
		return stepDynamicRequest{tree: value}, nil
	}
	if compiler.escaped {
		raw, err = json.Marshal(value, json.Deterministic(true))
		if err != nil {
			return nil, err
		}
	}
	return handler.DecodeRequest(raw)
}

// mapAwaitRetry loads a complete explicit policy or uses the validated default.
func mapAwaitRetry(kind StepKind, raw jsontext.Value, fallback *AwaitRetry) (*AwaitRetry, error) {
	if kind != StepKindAwait {
		if len(raw) != 0 {
			return nil, errors.New("retry is allowed only for kind=await")
		}
		return nil, nil //nolint:nilnil // Non-await steps do not have a retry policy.
	}
	if len(raw) == 0 {
		if fallback == nil {
			return nil, errors.New("retry is required for kind=await")
		}
		copyOfPolicy := *fallback
		return &copyOfPolicy, nil
	}
	if raw.Kind() != '{' {
		return nil, errors.New("retry must be an object")
	}
	var file awaitRetryFile
	if err := DecodeStrictJSON(raw, &file); err != nil {
		return nil, err
	}
	retry := AwaitRetry{TimeoutMS: file.TimeoutMS, IntervalMS: file.IntervalMS, MaxAttempts: 0}
	if len(file.MaxAttempts) != 0 {
		if err := DecodeStrictJSON(file.MaxAttempts, &retry.MaxAttempts); err != nil {
			return nil, fmt.Errorf("max_attempts: %w", err)
		}
		if retry.MaxAttempts <= 0 {
			return nil, errors.New("max_attempts must be > 0 when supplied")
		}
	}
	if err := validateAwaitRetry(retry); err != nil {
		return nil, err
	}
	return &retry, nil
}

// validateAwaitRetry checks that millisecond counts fit time.Duration.
func validateAwaitRetry(retry AwaitRetry) error {
	const maxMS = math.MaxInt64 / int64(time.Millisecond)
	if retry.TimeoutMS <= 0 || int64(retry.TimeoutMS) > maxMS {
		return errors.New("timeout_ms must be > 0 and fit time.Duration")
	}
	if retry.IntervalMS <= 0 || int64(retry.IntervalMS) > maxMS {
		return errors.New("interval_ms must be > 0 and fit time.Duration")
	}
	if retry.MaxAttempts < 0 {
		return errors.New("max_attempts cannot be negative")
	}
	return nil
}

// mapStepExpectations enforces mutually exclusive expectations and cleanup restrictions.
func mapStepExpectations[C any](file *stepFile, kind StepKind, handler Handler[C], codec StatusCodec, success string,
) (*responseExpectation, MatchMode, *errorExpectation, error) {
	if kind == StepKindCleanup && (len(file.Expect)+len(file.ExpectMode)+len(file.ExpectError) > 0) {
		return nil, "", nil, errors.New("expectations are not allowed on cleanup steps")
	}
	if len(file.ExpectError) != 0 {
		if len(file.Expect)+len(file.ExpectMode) > 0 {
			return nil, "", nil, errors.New("expect_error cannot be combined with expect or expect_mode")
		}
		expected, err := loadErrorExpectation(file.ExpectError, codec, success)
		if err != nil {
			return nil, "", nil, fmt.Errorf("expect_error: %w", err)
		}
		return nil, "", expected, nil
	}
	if len(file.Expect) == 0 {
		if len(file.ExpectMode) != 0 {
			return nil, "", nil, errors.New("expect_mode requires expect")
		}
		return nil, "", nil, nil
	}
	mode, err := loadMatchMode(file.ExpectMode)
	if err != nil {
		return nil, "", nil, fmt.Errorf("expect_mode: %w", err)
	}
	expect, err := loadResponseExpectation(file.Expect, mode, handler)
	if err != nil {
		return nil, "", nil, fmt.Errorf("expect: %w", err)
	}
	return expect, mode, nil, nil
}

// loadErrorExpectation validates the shape and rejects the success code.
func loadErrorExpectation(raw jsontext.Value, codec StatusCodec, success string) (*errorExpectation, error) {
	if raw.Kind() != '{' {
		return nil, errors.New("must be an object")
	}
	var file expectErrorFile
	if err := DecodeStrictJSON(raw, &file); err != nil {
		return nil, err
	}
	code, err := loadStatus(file.Code, codec)
	if err != nil {
		return nil, err
	}
	if code == success {
		return nil, fmt.Errorf("code %q must not be the success code", code)
	}
	text, err := optionalString(file.MessageContains)
	if err != nil {
		return nil, fmt.Errorf("message_contains: %w", err)
	}
	return &errorExpectation{code: code, messageContains: text}, nil
}

// loadStatus requires a fixture code before asking the codec to canonicalize it.
func loadStatus(raw string, codec StatusCodec) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("code is required")
	}
	code, err := codec.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("code: %w", err)
	}
	return code, nil
}

// mapAssertSection validates the case result and compiles any top-level response.
func mapAssertSection[C any](raw jsontext.Value, steps []Step[C], indexes map[string]int, hasStepExpectation bool,
	codec StatusCodec, success string,
) (Assert, error) {
	if len(raw) == 0 && hasStepExpectation {
		return Assert{Code: success, MessageContains: "", Response: nil, ResponseFromStep: "", ResponseMode: ""}, nil
	}
	if raw.Kind() != '{' {
		return Assert{}, errors.New("assert must be an object or omitted when a step declares an expectation")
	}
	var file assertFileSection
	if err := DecodeStrictJSON(raw, &file); err != nil {
		return Assert{}, err
	}
	code, err := loadStatus(file.Code, codec)
	if err != nil {
		return Assert{}, err
	}
	msg, err := optionalString(file.MessageContains)
	if err != nil {
		return Assert{}, fmt.Errorf("message_contains: %w", err)
	}
	target, err := optionalString(file.ResponseFromStep)
	if err != nil {
		return Assert{}, fmt.Errorf("response_from_step: %w", err)
	}
	target = strings.TrimSpace(target)
	if targetErr := validateResponseTarget(target, steps, indexes); targetErr != nil {
		return Assert{}, targetErr
	}
	assertion := Assert{Code: code, MessageContains: msg, Response: nil, ResponseFromStep: target, ResponseMode: ""}
	if code != success {
		if len(file.ResponseMode) != 0 {
			return Assert{}, fmt.Errorf("response_mode requires code=%s", success)
		}
		return assertion, nil
	}
	return mapSuccessfulAssert(assertion, file, steps, indexes, hasStepExpectation)
}

// validateResponseTarget rejects explicit targets that cannot produce an output.
func validateResponseTarget[C any](target string, steps []Step[C], indexes map[string]int) error {
	if target == "" {
		return nil
	}
	i, ok := indexes[target]
	if !ok {
		return fmt.Errorf("response_from_step: unknown step id %q", target)
	}
	if steps[i].expectError != nil {
		return fmt.Errorf("response_from_step %q points to an expect_error step", target)
	}
	return nil
}

// mapSuccessfulAssert prepares a response expectation against its probable target.
func mapSuccessfulAssert[C any](assertion Assert, file assertFileSection, steps []Step[C], indexes map[string]int,
	hasStepExpectation bool,
) (Assert, error) {
	if len(file.Response) == 0 {
		if !hasStepExpectation {
			return Assert{}, fmt.Errorf("response is required for code=%s without step expectations", assertion.Code)
		}
		if len(file.ResponseMode)+len(file.ResponseFromStep)+len(file.MessageContains) > 0 {
			return Assert{}, errors.New("response_mode, response_from_step and message_contains require response")
		}
		return assertion, nil
	}
	target, err := fixtureResponseTarget(steps, indexes, assertion.ResponseFromStep)
	if err != nil {
		return Assert{}, err
	}
	mode, err := loadMatchMode(file.ResponseMode)
	if err != nil {
		return Assert{}, fmt.Errorf("response_mode: %w", err)
	}
	result, err := loadResponseExpectation(file.Response, mode, target.Handler)
	if err != nil {
		return Assert{}, fmt.Errorf("response: %w", err)
	}
	assertion.Response = result
	assertion.ResponseMode = mode
	return assertion, nil
}

// fixtureResponseTarget selects the last action capable of producing a successful output.
func fixtureResponseTarget[C any](steps []Step[C], indexes map[string]int, target string) (Step[C], error) {
	if target != "" {
		return steps[indexes[target]], nil
	}
	for _, step := range slices.Backward(steps) {
		if step.Kind == StepKindAction && step.expectError == nil {
			return step, nil
		}
	}
	return Step[C]{}, errors.New("assert.response requires an output-producing action step or response_from_step")
}

// loadMatchMode parses a field whose absence defaults to exact.
func loadMatchMode(raw jsontext.Value) (MatchMode, error) {
	if len(raw) == 0 {
		return MatchModeExact, nil
	}
	text, err := optionalString(raw)
	if err != nil {
		return "", err
	}
	if text == "" {
		return "", errors.New("expected exact or partial")
	}
	return parseResponseMode(ResponseMode(text))
}

// parseResponseMode validates the selected comparison strategy.
func parseResponseMode(mode MatchMode) (MatchMode, error) {
	switch mode {
	case "", MatchModeExact:
		return MatchModeExact, nil
	case MatchModePartial:
		return MatchModePartial, nil
	default:
		return "", fmt.Errorf("unsupported value %q; allowed values are %q and %q", mode, MatchModeExact, MatchModePartial)
	}
}

// optionalString distinguishes an omitted field from a supplied non-string value.
func optionalString(raw jsontext.Value) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	if raw.Kind() != '"' {
		return "", errors.New("must be a string")
	}
	var text string
	err := DecodeStrictJSON(raw, &text)
	return text, err
}

// jsoncParserState describes the current state of the JSONC parser.
type jsoncParserState int

const (
	jsoncStateCode jsoncParserState = iota
	jsoncStateString
	jsoncStateLineComment
	jsoncStateBlockComment
)

// stripJSONCComments removes comments// and /* */ from JSONC.
func stripJSONCComments(source []byte) ([]byte, error) {
	var (
		state   = jsoncStateCode
		escaped bool
		result  bytes.Buffer
	)

	for index := 0; index < len(source); index++ {
		current := source[index]
		next, hasNext := peekJSONCByte(source, index)

		switch state {
		case jsoncStateString:
			state, escaped = handleStringState(current, escaped, &result)
		case jsoncStateLineComment:
			state = handleLineCommentState(current, &result)
		case jsoncStateBlockComment:
			var advance bool
			state, advance = handleBlockCommentState(current, next, hasNext, &result)
			if advance {
				index++
			}
		case jsoncStateCode:
			var advance bool
			state, advance = handleCodeState(current, next, hasNext, &result)
			if advance {
				index++
			}
		default:
			state = jsoncStateCode
		}
	}

	if state == jsoncStateBlockComment {
		return nil, errors.New("unterminated block comment")
	}

	return result.Bytes(), nil
}

// peekJSONCByte returns the next byte and the availability flag.
func peekJSONCByte(source []byte, index int) (byte, bool) {
	if index+1 >= len(source) {
		return 0, false
	}
	return source[index+1], true
}

// handleStringState handles a byte inside a string literal.
func handleStringState(current byte, escaped bool, result *bytes.Buffer) (jsoncParserState, bool) {
	result.WriteByte(current)
	if escaped {
		return jsoncStateString, false
	}
	if current == '\\' {
		return jsoncStateString, true
	}
	if current == '"' {
		return jsoncStateCode, false
	}
	return jsoncStateString, false
}

// handleLineCommentState handles the byte inside a single line comment.
func handleLineCommentState(current byte, result *bytes.Buffer) jsoncParserState {
	if current == '\n' {
		result.WriteByte('\n')
		return jsoncStateCode
	}
	return jsoncStateLineComment
}

// handleBlockCommentState handles the byte inside a multiline comment.
func handleBlockCommentState(
	current byte,
	next byte,
	hasNext bool,
	result *bytes.Buffer,
) (jsoncParserState, bool) {
	if current == '\n' {
		result.WriteByte('\n')
		return jsoncStateBlockComment, false
	}
	if current == '*' && hasNext && next == '/' {
		return jsoncStateCode, true
	}
	return jsoncStateBlockComment, false
}

// handleCodeState handles the byte in normal code.
func handleCodeState(
	current byte,
	next byte,
	hasNext bool,
	result *bytes.Buffer,
) (jsoncParserState, bool) {
	if current == '"' {
		result.WriteByte(current)
		return jsoncStateString, false
	}
	if current == '/' && hasNext {
		if next == '/' {
			return jsoncStateLineComment, true
		}
		if next == '*' {
			return jsoncStateBlockComment, true
		}
	}

	result.WriteByte(current)
	return jsoncStateCode, false
}
