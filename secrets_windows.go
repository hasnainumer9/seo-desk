package main

import (
	"errors"
	"syscall"
	"unsafe"
)

// Keys are locked with Windows' own data protection, so only this Windows account can read them.
var (
	crypt32   = syscall.NewLazyDLL("crypt32.dll")
	kernel32  = syscall.NewLazyDLL("kernel32.dll")
	protect   = crypt32.NewProc("CryptProtectData")
	unprotect = crypt32.NewProc("CryptUnprotectData")
	localFree = kernel32.NewProc("LocalFree")
)

type blob struct {
	size uint32
	data *byte
}

func crypt(p *syscall.LazyProc, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("nothing to read")
	}
	in, out := blob{uint32(len(b)), &b[0]}, blob{}
	const noPrompt = 1
	r, _, err := p.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, noPrompt, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.data)))
	return append([]byte(nil), unsafe.Slice(out.data, out.size)...), nil
}
func seal(b []byte) ([]byte, error)   { return crypt(protect, b) }
func unseal(b []byte) ([]byte, error) { return crypt(unprotect, b) }
