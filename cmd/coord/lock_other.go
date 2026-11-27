//go:build !unix

package main

import "os"

// Non-unix builds are not a supported target; without a lock the worst case is
// a duplicate agent on a racing first call, never a corrupted identity.
func withFileLock(_ string, fn func() error) error { return fn() }

func signalZero(_ *os.Process) bool { return true }
