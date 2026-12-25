//go:build !darwin

package memory

// ReadHost reads nothing outside macOS. On Linux, sbxray may itself run
// inside a sandbox, where the memory it could read is that sandbox's, not
// the host's, so it does not read it at all.
func ReadHost() Host {
	return Host{
		Pressure: PressureUnknown,
		Problem:  "ホストのメモリ・スワップ・メモリ圧力は macOS でだけ読みます。この OS では不明としています（sandbox の中で実行しても、読めるのはその sandbox のメモリで、ホストのものではありません）。",
	}
}
