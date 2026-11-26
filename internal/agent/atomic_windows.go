//go:build windows

package agent

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var moveFileEx = kernel32.NewProc("MoveFileExW")

func atomicReplace(source string, destination string) error {
	from, err := syscall.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	// MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH
	result, _, callErr := moveFileEx.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), uintptr(0x1|0x8))
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	if result == 0 {
		if callErr != nil && !errors.Is(callErr, syscall.Errno(0)) {
			return callErr
		}
		return &os.LinkError{Op: "rename", Old: source, New: destination, Err: syscall.Errno(0)}
	}
	return nil
}

func syncDirectory(path string) error {
	return nil
}
