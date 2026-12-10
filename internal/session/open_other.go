//go:build !unix

package session

import (
	"fmt"
	"os"
)

func openNoFollowReadOnly(path string) (*os.File, error) {
	return os.Open(path)
}

func fileVersionTag(info os.FileInfo) string {
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}
