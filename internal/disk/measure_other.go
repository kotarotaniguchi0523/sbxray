//go:build !linux

package disk

// Measure reads nothing outside Linux: a sandbox is a Linux VM, so this
// machine is its host.
func Measure(Where) Snapshot {
	return Snapshot{Source: "none", Problem: outsideProblem}
}
