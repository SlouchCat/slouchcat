//go:build !linux

package storage

import (
	"errors"
	"os"
)

// Live TV runs on Linux only (the container); elsewhere the location is never set up.
var errUnsupported = errors.New("storage: not supported on this platform")

func dirInfo(*os.File) (folderInfo, error) { return folderInfo{}, errUnsupported }

func volumeFree(string) (free, total uint64, err error) { return 0, 0, errUnsupported }

func procMounts() ([]Mount, error) { return nil, errUnsupported }
