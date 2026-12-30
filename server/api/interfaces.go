package api

import (
	"time"

	"github.com/jaychinthrajah/claude-controller/server/managed"
)

// SessionManager abstracts the managed.Manager for testability.
// The real *managed.Manager satisfies this interface.
type SessionManager interface {
	EnsureProcess(sessionID string, opts managed.SpawnOpts) (*managed.Process, error)
	SendTurn(sessionID string, messageJSON string) error
	Interrupt(sessionID string) error
	IsRunning(sessionID string) bool
	GetBroadcaster(sessionID string) *managed.Broadcaster
	GracefulShutdown(sessionID string, timeout time.Duration) error
	RunCompact(sessionID string, resumeID string, cwd string, timeout time.Duration) error
	TeardownWithReason(sessionID string, timeout time.Duration, reason string) error
	SpawnShell(sessionID string, opts managed.ShellOpts) (*managed.Process, error)
	Config() managed.Config
	UpdateConfig(cfg managed.Config)

	// Interactive mode (long-lived Claude Code under a PTY)
	EnsureInteractive(sessionID string, opts managed.InteractiveOpts) (*managed.InteractiveProc, error)
	IsInteractiveRunning(sessionID string) bool
	SendPrompt(sessionID, text string) error
	SendKeys(sessionID, seq string) error
	InterruptInteractive(sessionID string) error
	InterruptInteractiveWithCause(sessionID string, cause managed.HarnessCause) error
	ConsumeHarnessInterrupt(sessionID string) (managed.HarnessCause, bool)
	ConsumeHarnessShutdown(sessionID string) (string, bool)
	DropHarnessNotes(sessionID string)
	SetTranscript(sessionID, path string)
	SignalStop(sessionID string)
	TouchInteractive(sessionID string)
	MarkInteractiveRequest(sessionID string)
	StopEvents(sessionID string) <-chan struct{}
	ShutdownInteractive(sessionID string, timeout time.Duration) error
}
