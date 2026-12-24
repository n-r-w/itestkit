package itestkit

// Case describes a loaded integration case.
type Case[C any] struct {
	// Name uniquely identifies the case within the load.
	Name string
	// SourcePath is the fixture path in the source filesystem.
	SourcePath string
	// Description is the fixture's optional scenario summary.
	Description string
	// Labels are fixture tags, in author-supplied order.
	Labels []string
	// SuccessCode is the canonical success status resolved at load time.
	SuccessCode string
	// Steps contains the steps in execution order.
	Steps []Step[C]
	// Assert holds the optional case-level result expectation.
	Assert Assert
}

// CaseInfo exposes case metadata without the harness type.
type CaseInfo struct {
	// Name identifies the case.
	Name string
	// SourcePath is the case path in the fixture source.
	SourcePath string
	// Description describes the scenario.
	Description string
	// Labels are the tags attached to the case.
	Labels []string
}

// StepKind describes a step's role in execution.
type StepKind string

// The supported roles cover setup, actions, queued work, assertions, and cleanup.
const (
	StepKindPrepare StepKind = "prepare"
	StepKindAction  StepKind = "action"
	StepKindPublish StepKind = "publish"
	StepKindAwait   StepKind = "await"
	StepKindVerify  StepKind = "verify"
	StepKindCleanup StepKind = "cleanup"
)

// AwaitRetry bounds the retries of an await step.
type AwaitRetry struct {
	// TimeoutMS is the total observation budget in milliseconds.
	TimeoutMS int
	// IntervalMS is the delay between attempts in milliseconds.
	IntervalMS int
	// MaxAttempts is the total attempt cap; zero leaves only the timeout bound.
	MaxAttempts int
}

// Step stores a handler, its request, and the step-level expectations.
type Step[C any] struct {
	// ID names the step output within the case.
	ID string
	// Kind specifies the step's role in execution.
	Kind StepKind
	// HandlerName is the registered fixture name.
	HandlerName string
	Handler     Handler[C]
	// Request is the decoded request or a deferred request template.
	Request any
	// Retry bounds an await step.
	Retry *AwaitRetry
	// expect captures a response expectation, including explicit null.
	expect *responseExpectation
	// expectMode determines how to compare the step response.
	expectMode MatchMode
	// expectError captures a handler error expectation.
	expectError *errorExpectation
}

// ResponseMode specifies how a successful response is compared.
type ResponseMode = MatchMode

const (
	// ResponseModeExact requires a complete match.
	ResponseModeExact = MatchModeExact
	// ResponseModePartial compares expected object fields as a subset.
	ResponseModePartial = MatchModePartial
)

// Assert stores the case-level expected status and optional response.
type Assert struct {
	// Code is the canonical expected status.
	Code string
	// MessageContains checks for a literal substring in the result.
	MessageContains string
	// Response holds the response expectation; nil means no comparison.
	Response any
	// ResponseFromStep overrides the default output-producing action.
	ResponseFromStep string
	// ResponseMode selects full or subset comparison.
	ResponseMode ResponseMode
}
