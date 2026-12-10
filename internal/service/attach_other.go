//go:build !unix

package service

import (
	"errors"
	"os"
	"path/filepath"
)

func writeAttachmentFile(destination string, data []byte, overwrite bool) error {
	if err := rejectAttachmentLinks(destination); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE
	if !overwrite {
		flags |= os.O_EXCL
	}
	f, err := os.OpenFile(destination, flags, 0o666)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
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
