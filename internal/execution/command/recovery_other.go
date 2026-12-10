//go:build !linux

package command

func Recovered(string, Observation) bool { return false }
