//go:build !linux

package evals_test

import "testing"

// The portable storage eval still checks for visible effects of following links.
func watchOutsideStorageAccess(_ *testing.T, _ ...string) func() { return func() {} }
