//go:build !linux

package backups

// DiskUsage is only implemented on Linux, the platform of the server image.
func (m *Manager) DiskUsage() (free, total uint64, ok bool) {
	return 0, 0, false
}
