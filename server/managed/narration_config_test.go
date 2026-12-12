package managed

import (
	"os"
	"testing"
)

// unsetEnv removes key for the duration of the test. t.Setenv first so the
// original value is restored on cleanup, then Unsetenv to test the unset case.
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	os.Unsetenv(key)
}

func TestNarrationEnabledDefaultOn(t *testing.T) {
	// Unset env var means narration is on by default.
	unsetEnv(t, NarrationEnvVar)

	if !NarrationEnabled() {
		t.Fatal("NarrationEnabled() = false with env var unset; want true (default on)")
	}
}

func TestNarrationEnabledRecognizesOffValues(t *testing.T) {
	for _, v := range []string{"0", "false", "off", "disabled", "no", "FALSE", " Off "} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(NarrationEnvVar, v)
			if NarrationEnabled() {
				t.Fatalf("NarrationEnabled() = true with %s=%q; want false", NarrationEnvVar, v)
			}
		})
	}
}

func TestNarrationEnabledOnValues(t *testing.T) {
	for _, v := range []string{"1", "true", "on", "yes", "anything-else", ""} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(NarrationEnvVar, v)
			if !NarrationEnabled() {
				t.Fatalf("NarrationEnabled() = false with %s=%q; want true", NarrationEnvVar, v)
			}
		})
	}
}

func TestNarrationToggleSuppressesEmission(t *testing.T) {
	t.Setenv(NarrationEnvVar, "0")

	var got []string
	emit := func(s string) { got = append(got, s) }

	if emitted := EmitNarration(emit, `{"type":"narration","source":"thinking","text":"x"}`); emitted {
		t.Fatal("EmitNarration reported emitted=true while toggle is off")
	}
	if len(got) != 0 {
		t.Fatalf("emit was called %d time(s) while toggle is off; want 0", len(got))
	}
}

func TestNarrationToggleAllowsEmissionByDefault(t *testing.T) {
	unsetEnv(t, NarrationEnvVar)

	var got []string
	emit := func(s string) { got = append(got, s) }

	payload := `{"type":"narration","source":"tool_intent","text":"Run tests"}`
	if emitted := EmitNarration(emit, payload); !emitted {
		t.Fatal("EmitNarration reported emitted=false with toggle at default (on)")
	}
	if len(got) != 1 || got[0] != payload {
		t.Fatalf("emit calls = %v; want exactly [%q]", got, payload)
	}
}

func TestEmitNarrationNilEmitter(t *testing.T) {
	unsetEnv(t, NarrationEnvVar)
	if EmitNarration(nil, "x") {
		t.Fatal("EmitNarration(nil, ...) = true; want false (and no panic)")
	}
}
