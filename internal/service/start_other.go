//go:build !windows

package service

import "errors"

// startNow is for Windows, which has no service manager to start the program.
func startNow(string) (bool, error) {
	return false, errors.New("only Windows starts the program this way")
}
