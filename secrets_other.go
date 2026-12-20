//go:build !windows

package main

// Used for testing only. The app is built for Windows, where the file is locked.
func seal(b []byte) ([]byte, error)   { return b, nil }
func unseal(b []byte) ([]byte, error) { return b, nil }
