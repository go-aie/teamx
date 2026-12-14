//go:build !darwin

package dsh

func currentBoot() *localBoot { return nil }
