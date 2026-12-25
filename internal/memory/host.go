// Package memory diagnoses memory pressure across sandboxes. It keeps three
// things apart that are easy to confuse: the memory a sandbox uses inside
// its VM (the guest), the limit it was given, and the state of the host
// that runs every VM. It only reads: nothing here stops a sandbox, removes
// one, or changes a setting.
package memory

import "encoding/binary"

// Host is what the host OS reported about its own memory. A value left nil
// (or a Pressure of PressureUnknown) was not read and is shown as unknown,
// never guessed.
type Host struct {
	// Source names where the values came from; empty when nothing was read.
	Source string `json:"source,omitempty"`
	// Problem explains in Japanese why some values are unknown.
	Problem string `json:"problem,omitempty"`
	// TotalBytes is the physical memory (hw.memsize on macOS).
	TotalBytes *uint64 `json:"totalBytes"`
	// Swap is the swap usage (vm.swapusage on macOS).
	Swap *Swap `json:"swap"`
	// Pressure is the memory pressure level the kernel reports.
	Pressure Pressure `json:"pressure"`
}

// Swap is the host's swap usage in bytes.
type Swap struct {
	TotalBytes uint64 `json:"totalBytes"`
	UsedBytes  uint64 `json:"usedBytes"`
}

// Pressure is the host's memory pressure level.
type Pressure string

// The pressure levels. macOS reports normal, warning, or critical through
// kern.memorystatus_vm_pressure_level.
const (
	PressureUnknown  Pressure = "unknown"
	PressureNormal   Pressure = "normal"
	PressureWarning  Pressure = "warning"
	PressureCritical Pressure = "critical"
)

// pressureFromLevel maps the value of kern.memorystatus_vm_pressure_level.
// XNU converts its internal level to the dispatch levels before returning
// it (sysctl_memorystatus_vm_pressure_level in
// bsd/kern/kern_memorystatus_notify.c), which bsd/sys/event_private.h
// defines as NOTE_MEMORYSTATUS_PRESSURE_NORMAL (1), _WARN (2), and
// _CRITICAL (4). Any other value is unknown.
func pressureFromLevel(level uint32) Pressure {
	switch level {
	case 1:
		return PressureNormal
	case 2:
		return PressureWarning
	case 4:
		return PressureCritical
	}
	return PressureUnknown
}

// decodeSwap reads struct xsw_usage (bsd/sys/sysctl.h in XNU), whose first
// three fields are the total, available, and used swap as u_int64_t, in
// the machine's byte order. It reports false for a shorter buffer or a
// used size larger than the total.
func decodeSwap(b []byte) (Swap, bool) {
	if len(b) < 24 {
		return Swap{}, false
	}
	total := binary.NativeEndian.Uint64(b[0:8])
	used := binary.NativeEndian.Uint64(b[16:24])
	if used > total {
		return Swap{}, false
	}
	return Swap{TotalBytes: total, UsedBytes: used}, true
}
