package api

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// TestWebMessageDuringPendingToolCallRecordsHarnessCause: a web message sent
// while an AskUserQuestion or relayed permission request is pending gets
// delivered with SendPrompt, whose ESC dismisses the dialog and makes the CLI
// record "the user doesn't want to proceed". That rejection must be labeled
// as a harness cause (message_dismissed_question) before the prompt goes out,
// never left as an unlabeled user rejection (#414).
func TestWebMessageDuringPendingToolCallRecordsHarnessCause(t *testing.T) {
	const want = managed.HarnessCause("message_dismissed_question")
	cases := []struct {
		name  string
		state string
		seed  func(e *questionTestEnv)
	}{
		{"question pending", "waiting", func(e *questionTestEnv) {
			e.s.pendingQuestions.Set(e.id, &PendingQuestion{ToolUseID: "toolu_q", Questions: []PendingQuestionItem{storedQuestion(2, false)}, CreatedAt: time.Now()})
		}},
		{"permission pending", "input_needed", func(e *questionTestEnv) {
			e.s.permissions.Set(e.id, &PendingPermission{ToolName: "Bash", ResponseCh: make(chan string, 1), CreatedAt: time.Now()})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newQuestionTestEnv(t)
			e.mock.ConfigValue = managed.Config{Mode: "interactive", BinaryPath: "/usr/local/bin/claude-controller", ServerPort: 8080}
			e.mock.SetInteractiveRunning(e.id, true)
			if err := e.s.store.UpdateActivityState(e.id, tc.state); err != nil {
				t.Fatal(err)
			}
			tc.seed(e)
			sess, err := e.s.store.GetSession(e.id)
			if err != nil {
				t.Fatal(err)
			}

			rec := httptest.NewRecorder()
			e.s.handleSendMessageInteractive(rec, sess, "your question was interrupted", "", nil)

			if c := e.mock.InterruptCausesCopy(); len(c) != 1 || c[0] != want {
				t.Fatalf("harness causes = %v, want [%s]", c, want)
			}
			if c, ok := e.mock.ConsumeHarnessInterrupt(e.id); !ok || c != want {
				t.Fatalf("pending harness cause = %q (ok=%v), want %q for UserPromptSubmit", c, ok, want)
			}
			msgs, _ := e.s.store.ListMessages(e.id)
			harnessIdx, userIdx := -1, -1
			for i, m := range msgs {
				switch m.Role {
				case "harness_interrupt":
					if harnessIdx == -1 {
						harnessIdx = i
					}
				case "user":
					if userIdx == -1 {
						userIdx = i
					}
				}
			}
			if harnessIdx == -1 {
				t.Fatal("no harness_interrupt row persisted")
			}
			if userIdx != -1 && harnessIdx > userIdx {
				t.Errorf("harness_interrupt row (%d) should precede the user message (%d)", harnessIdx, userIdx)
			}
		})
	}
}

// TestWebMessageWithNothingPendingRecordsNoHarnessCause: an ordinary send
// with no pending tool call must not record a harness cause.
func TestWebMessageWithNothingPendingRecordsNoHarnessCause(t *testing.T) {
	e := newQuestionTestEnv(t)
	e.mock.ConfigValue = managed.Config{Mode: "interactive", BinaryPath: "/usr/local/bin/claude-controller", ServerPort: 8080}
	e.mock.SetInteractiveRunning(e.id, true)
	_ = e.s.store.UpdateActivityState(e.id, "waiting")
	sess, _ := e.s.store.GetSession(e.id)
	rec := httptest.NewRecorder()
	e.s.handleSendMessageInteractive(rec, sess, "hello", "", nil)
	if c := e.mock.InterruptCausesCopy(); len(c) != 0 {
		t.Fatalf("harness causes = %v, want none", c)
	}
}
