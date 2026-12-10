//go:build unix

package service

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func writeAttachmentFile(destination string, data []byte, overwrite bool) error {
	if err := rejectAttachmentLinks(destination); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	flags := syscall.O_WRONLY | syscall.O_CREAT | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if !overwrite {
		flags |= syscall.O_EXCL
	}
	fd, err := syscall.Open(destination, flags, 0o666)
	if err != nil {
		return &os.PathError{Op: "open", Path: destination, Err: err}
	}
	f := os.NewFile(uintptr(fd), destination)
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("Attachment destination must be a regular file without hard links")
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
		return errors.New("Attachment destination must be a regular file without hard links")
	}
	if overwrite {
		if err := f.Truncate(0); err != nil {
			return err
		}
	}
	_, err = f.Write(data)
	return err
}
