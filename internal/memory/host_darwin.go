//go:build darwin

package memory

import (
	"strings"

	"golang.org/x/sys/unix"
)

// ReadHost reads the host's physical memory, swap usage, and memory
// pressure through sysctl. Each value it cannot read stays unknown.
func ReadHost() Host {
	h := Host{Source: "macOS sysctl", Pressure: PressureUnknown}
	var missing []string
	if v, err := unix.SysctlUint64("hw.memsize"); err == nil && v > 0 {
		h.TotalBytes = &v
	} else {
		missing = append(missing, "物理メモリ")
	}
	if b, err := unix.SysctlRaw("vm.swapusage"); err == nil {
		if s, ok := decodeSwap(b); ok {
			h.Swap = &s
		}
	}
	if h.Swap == nil {
		missing = append(missing, "スワップ")
	}
	if v, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level"); err == nil {
		h.Pressure = pressureFromLevel(v)
	}
	if h.Pressure == PressureUnknown {
		missing = append(missing, "メモリ圧力")
	}
	if len(missing) > 0 {
		h.Problem = "macOS から読めなかった値は不明としています: " + strings.Join(missing, "、")
	}
	return h
}
