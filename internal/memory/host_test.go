package memory

import (
	"encoding/binary"
	"testing"
)

func TestPressureFromLevelFollowsTheDispatchLevels(t *testing.T) {
	t.Parallel()
	for level, want := range map[uint32]Pressure{
		0: PressureUnknown, 1: PressureNormal, 2: PressureWarning, 3: PressureUnknown, 4: PressureCritical, 8: PressureUnknown,
	} {
		if got := pressureFromLevel(level); got != want {
			t.Errorf("pressureFromLevel(%d) = %q, want %q", level, got, want)
		}
	}
}

func TestDecodeSwapReadsTotalAndUsed(t *testing.T) {
	t.Parallel()
	// Arrange: struct xsw_usage {total, avail, used u64; pagesize u32; encrypted i32}
	b := make([]byte, 32)
	binary.NativeEndian.PutUint64(b[0:], uint64(4)<<30)
	binary.NativeEndian.PutUint64(b[8:], uint64(1)<<30)
	binary.NativeEndian.PutUint64(b[16:], uint64(3)<<30)
	binary.NativeEndian.PutUint32(b[24:], 16384)

	// Act
	s, ok := decodeSwap(b)

	// Assert
	if !ok || s.TotalBytes != uint64(4)<<30 || s.UsedBytes != uint64(3)<<30 {
		t.Fatalf("decodeSwap = %+v, %v", s, ok)
	}
	if _, ok := decodeSwap(b[:23]); ok {
		t.Error("a buffer shorter than the three sizes must not decode")
	}
	binary.NativeEndian.PutUint64(b[16:], uint64(5)<<30)
	if _, ok := decodeSwap(b); ok {
		t.Error("used above total must not decode")
	}
}
