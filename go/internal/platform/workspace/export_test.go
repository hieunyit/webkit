package workspace

// OpenRoots counts the per-plugin directory handles still open (W3 test).
func OpenRoots(m *Manager) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.by {
		s.mu.Lock()
		if s.root != nil {
			n++
		}
		s.mu.Unlock()
	}
	return n
}

// SetAfterReserve installs a hook run between a write's quota reservation and the file write (W2 test).
func SetAfterReserve(f func()) { testAfterReserve = f }
