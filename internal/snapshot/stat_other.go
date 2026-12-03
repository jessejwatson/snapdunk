//go:build !unix

package snapshot

import "io/fs"

func statSys(fs.FileInfo) (uint64, uint32, uint32) { return 0, 0, 0 }
