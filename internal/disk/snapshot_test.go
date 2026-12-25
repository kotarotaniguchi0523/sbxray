package disk

import (
	"encoding/json"
	"strings"
	"testing"
)

const dfFull = `Filesystem     Type     1024-blocks      Used Available Capacity Mounted on
overlay        overlay     20971520  20520960    450560      98% /
/dev/vdd       ext4        10218772       840   9677260       1% /var/lib/docker
tmpfs          tmpfs           1024      1024         0     100% /dev/shm
host           virtiofs   971350180 566480384 404869796      59% /work/my app
Filesystem     Type     Inodes IUsed   IFree IUse% Mounted on
overlay        overlay 1310720 93399 1217321    8% /
tmpfs          tmpfs         0     0       0     - /dev/shm
`

func TestParseSnapshotDf(t *testing.T) {
	t.Parallel()
	s, err := ParseSnapshot([]byte(dfFull))
	if err != nil {
		t.Fatal(err)
	}
	r := Diagnose(s)

	if root := r.Filesystems[0]; root.Bytes.UsedPercent != 98 || root.Bytes.Available != 440<<20 || root.Inodes.UsedPercent != 8 {
		t.Errorf("root = %+v %+v", root.Bytes, root.Inodes)
	}
	if r.Status != "high" || r.MeasuredAt != nil || len(r.Filesystems) != 3 || r.Filesystems[1].Inodes != nil {
		t.Errorf("report = %+v", r)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "my app") {
		t.Errorf("a path from the snapshot leaked: %s", b)
	}
}

func TestParseSnapshotRefusesWhatCannotBeTheGuests(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]string{
		"empty": "",
		// macOS's df -Pk has no Type column, and its / is the host's.
		"macOS df":       "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/disk3s1s1 971350180 10485760 404869796 3% /\n",
		"human sizes":    "Filesystem Type Size Used Avail Use% Mounted on\noverlay overlay 20G 19G 440M 98% /\n",
		"broken JSON":    `{"kind":`,
		"another report": `{"schemaVersion":"1","kind":"memory-diagnosis"}`,
		"later schema":   `{"schemaVersion":"2","kind":"disk-diagnosis"}`,
		"two roots":      `{"schemaVersion":"1","kind":"disk-diagnosis","filesystems":[{"kind":"guest-root"},{"kind":"guest-root"}]}`,
		"negative":       `{"schemaVersion":"1","kind":"disk-diagnosis","filesystems":[{"kind":"guest-root","bytes":{"total":-1}}]}`,
	} {
		if s, err := ParseSnapshot([]byte(in)); err == nil {
			t.Errorf("%s: accepted as %+v", name, s)
		}
	}
}

func TestParseSnapshotLeavesBadNumbersUnknown(t *testing.T) {
	t.Parallel()
	const header = "Filesystem Type 1024-blocks Used Available Capacity Mounted on\n"
	for name, in := range map[string]string{
		"overflow":     header + "overlay overlay 99999999999999999999999 1 1 1% /\n",
		"too large":    header + "overlay overlay 18014398509481984 1 1 1% /\n",
		"inconsistent": header + "overlay overlay 100 90 90 50% /\n",
		"host at /":    header + "host virtiofs 100 99 1 99% /\n",
		"other units":  header + "Filesystem Type 1M-blocks Used Available Capacity Mounted on\noverlay overlay 100 99 1 99% /\n",
		"json":         `{"schemaVersion":"1","kind":"disk-diagnosis","filesystems":[{"kind":"guest-root","bytes":{"total":10,"used":20,"available":0,"usedPercent":99}}]}`,
	} {
		s, err := ParseSnapshot([]byte(in))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if r := Diagnose(s); r.Status != "unknown" || len(r.Findings) != 0 {
			t.Errorf("%s: status %s, findings %+v", name, r.Status, r.Findings)
		}
	}
}

func TestParseSnapshotTakesNoTextFromJSON(t *testing.T) {
	t.Parallel()
	const in = `{"schemaVersion":"1","kind":"disk-diagnosis","measuredAt":"2026-12-25T00:00:00Z","problem":"LEAK","notes":["LEAK"],
"filesystems":[{"kind":"guest-root","label":"LEAK","bytes":{"total":100,"used":10,"available":90,"usedPercent":99}},{"kind":"LEAK"}],
"caches":[{"id":"LEAK","bytes":9},{"id":"npm","bytes":2097152},{"id":"npm","bytes":1}],
"cleanupCandidates":[{"id":"npm","command":"LEAK"}]}`
	s, err := ParseSnapshot([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	r := Diagnose(s)

	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "LEAK") {
		t.Errorf("text from the snapshot leaked: %s", b)
	}
	if r.MeasuredAt == nil || r.Filesystems[0].Bytes.UsedPercent != 10 || len(r.Candidates) != 1 || *r.Candidates[0].Bytes != 2<<20 {
		t.Errorf("report = %+v", r)
	}
}
