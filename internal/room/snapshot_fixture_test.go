//go:build !darwin || integration || e2e

package room

func fixtureSnapshotOps() snapshotOps { return defaultSnapshotOps() }
