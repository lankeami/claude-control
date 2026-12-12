package managed

import (
	"os"
	"strings"
)

// NarrationEnvVar is the server-level toggle for narration emission in
// managed sessions (thinking summaries and per-tool intent lines derived
// from the transcript). Narration is ON by default; set this variable to
// one of the recognized off values ("0", "false", "off", "disabled", "no",
// case-insensitive) to suppress it.
const NarrationEnvVar = "CLAUDE_CONTROLLER_NARRATION"

// NarrationEnabled reports whether narration events should be emitted.
// Unset, empty, or any unrecognized value means enabled (default on).
func NarrationEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(NarrationEnvVar))) {
	case "0", "false", "off", "disabled", "no":
		return false
	}
	return true
}

// EmitNarration is the single guard point narration events must route
// through before reaching the SSE pipeline / message persistence. It calls
// emit with the serialized narration event only when the narration toggle
// is on, and reports whether the event was emitted.
func EmitNarration(emit func(string), payload string) bool {
	if emit == nil || !NarrationEnabled() {
		return false
	}
	emit(payload)
	return true
}
