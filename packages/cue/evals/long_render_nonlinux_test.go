//go:build !linux

package evals_test

import "os"

func deliveryPeakRSS(*os.ProcessState) int64 { return 0 }
