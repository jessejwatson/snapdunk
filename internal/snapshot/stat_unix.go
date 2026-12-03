//go:build unix

package snapshot

import (
	"io/fs"
	"syscall"
)

func statSys(info fs.FileInfo) (ino uint64, uid, gid uint32) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino), st.Uid, st.Gid
	}
	return 0, 0, 0
}
