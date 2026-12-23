package router

// RequestSignals contains lightweight routing signals (media presence,
// approximate character length, background-request markers) without storing body.
type RequestSignals struct {
	HasImage          bool
	HasVideo          bool
	HasTools          bool
	MessageCount      int
	ApproxInputTokens int
	SystemPreview     string
	LastUserPreview   string
}
