package backups

import (
	"io"
	"os"
	"syscall"
)

func diskFree(path string) (total, used, free uint64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, 0, err
	}
	bs := uint64(st.Bsize)
	total = st.Blocks * bs
	free = st.Bavail * bs
	return total, total - st.Bfree*bs, free, nil
}

var _ = io.Discard
var _ = os.Getpid
