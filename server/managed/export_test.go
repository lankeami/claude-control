package managed

// PendingHarnessInterrupt reports the cause of the session's pending harness
// interrupt without clearing it.
func (m *Manager) PendingHarnessInterrupt(sessionID string) (HarnessCause, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cause, ok := m.harnessInterrupts[sessionID]
	return cause, ok
}
