//go:build linux

package backups

import "syscall"

// DiskUsage returns the free and total bytes of the backup file system.
func (m *Manager) DiskUsage() (free, total uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(m.dir, &st); err != nil {
		return 0, 0, false
	}
	bsize := uint64(st.Bsize)
	return st.Bavail * bsize, st.Blocks * bsize, true
}
