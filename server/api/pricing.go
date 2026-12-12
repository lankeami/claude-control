package api

import "unicode/utf8"

const (
	ModelHaiku  = "claude-haiku-5-5"
	ModelSonnet = "claude-sonnet-5-5"
	ModelOpus   = "claude-opus-5-5"
	ModelFable  = "claude-fable-5-2"

	// EscalateAfterChars is the message length threshold (in Unicode code points)
	// above which selectModel auto-escalates to Sonnet.
	EscalateAfterChars = 500
)

// modelPrices maps model IDs to USD cost per 1M tokens.
// Source: platform.claude.com pricing docs, fetched 2026-12-12.
// Haiku uses the base (<=100K-token prompt) rate; prompts over 100K
// bill at 5x, so calcCost slightly underestimates very long Haiku turns.
// Update via the update-claude-models skill when Anthropic changes rates.
var modelPrices = map[string]struct{ InputPer1M, OutputPer1M float64 }{
	ModelHaiku:  {0.10, 0.50},
	ModelSonnet: {2.00, 10.00},
	ModelOpus:   {4.00, 20.00},
	ModelFable:  {8.00, 40.00},
}

// selectModel picks the model for a managed session turn.
// Priority: explicit user override > image presence > message length > default (Haiku).
// Message length is measured in Unicode code points, not bytes.
func selectModel(message string, hasImages bool, userOverride string) string {
	if userOverride != "" {
		return userOverride
	}
	if hasImages || utf8.RuneCountInString(message) > EscalateAfterChars {
		return ModelSonnet
	}
	return ModelHaiku
}

// calcCost returns the estimated USD cost for a single turn.
// Returns 0 for unknown models — never panics.
func calcCost(model string, inputTokens, outputTokens int) float64 {
	p, ok := modelPrices[model]
	if !ok {
		return 0
	}
	return (float64(inputTokens)/1e6)*p.InputPer1M +
		(float64(outputTokens)/1e6)*p.OutputPer1M
}
