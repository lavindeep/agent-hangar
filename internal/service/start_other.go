//go:build !windows

package service

import "errors"

// outlives and startNow are for Windows, which has no service manager to start the program.
func outlives(string) (bool, error) { return false, nil }

func startNow(string) error { return errors.New("only Windows starts the program this way") }
