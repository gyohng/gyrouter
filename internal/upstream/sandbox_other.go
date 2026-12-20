//go:build !linux

package upstream

import "errors"

// Confine is Linux's: Landlock is a feature of its kernel.
func Confine([]string) error { return errors.New("landlock needs Linux") }
