//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package main

import "errors"

func lockDrain(string) (func(), error) {
	return nil, errors.New("staging drain requires a system with POSIX file locking")
}
