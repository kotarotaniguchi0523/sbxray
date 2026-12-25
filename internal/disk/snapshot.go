package disk

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MaxSnapshot bounds the size of a snapshot.
const MaxSnapshot = 1 << 20

// ParseSnapshot reads what was measured in a guest earlier: the output of
// `sbxray disk diagnose --json`, or of `df -PkT` and `df -PiT` together or
// alone. Only numbers and known identifiers are taken from it, never text.
func ParseSnapshot(b []byte) (Snapshot, error) {
	if t := bytes.TrimSpace(b); len(t) > 0 && t[0] == '{' {
		return parseJSON(t)
	}
	return parseDF(string(b))
}

func parseJSON(b []byte) (Snapshot, error) {
	var doc struct {
		SchemaVersion string       `json:"schemaVersion"`
		Kind          string       `json:"kind"`
		MeasuredAt    *time.Time   `json:"measuredAt"`
		Filesystems   []Filesystem `json:"filesystems"`
		Caches        []CacheSize  `json:"caches"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return Snapshot{}, errors.New("the snapshot is not valid JSON")
	}
	if doc.Kind != "disk-diagnosis" || doc.SchemaVersion != "1" {
		return Snapshot{}, errors.New(`the snapshot is not a schemaVersion "1" disk-diagnosis document`)
	}
	s := Snapshot{Source: "snapshot-json"}
	if doc.MeasuredAt != nil {
		s.MeasuredAt = *doc.MeasuredAt
	}
	for _, f := range doc.Filesystems {
		switch f.Kind {
		case GuestRoot, GuestDocker:
			if has(s.Filesystems, f.Kind) {
				return Snapshot{}, errors.New("the snapshot lists the same guest filesystem twice")
			}
		case GuestVolume, HostShared:
		default:
			continue
		}
		s.Filesystems = append(s.Filesystems, Filesystem{Kind: f.Kind, Bytes: recheck(f.Bytes), Inodes: recheck(f.Inodes)})
	}
	seen := map[string]bool{}
	for _, c := range doc.Caches {
		for _, known := range caches {
			if known.id == c.ID && !seen[c.ID] {
				seen[c.ID] = true
				s.Caches = append(s.Caches, c)
			}
		}
	}
	return s, nil
}

func recheck(a *Amount) *Amount {
	if a == nil {
		return nil
	}
	return newAmount(a.Total, a.Used, a.Available)
}

var (
	dfHeader = regexp.MustCompile(`^Filesystem\s+Type\s+(1024-blocks|1K-blocks|Inodes)\s`)
	dfRow    = regexp.MustCompile(`^(\S.*?)\s+(\S+)\s+(\d+)\s+(\d+)\s+(\d+)\s+(?:\d+%|-)\s+(/.*)$`)
)

// parseDF reads GNU df tables. The Type column is required: without it a
// host mount could pass for the guest's disk, and macOS's df, whose / is
// the host's, has none.
func parseDF(text string) (Snapshot, error) {
	s := Snapshot{Source: "snapshot-df"}
	at := map[string]int{}
	unit, tables := uint64(0), 0
	inodes := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r ")
		if m := dfHeader.FindStringSubmatch(line); m != nil {
			inodes, unit = m[1] == "Inodes", 1024
			if inodes {
				unit = 1
			}
			tables++
			continue
		}
		if strings.HasPrefix(line, "Filesystem") {
			unit = 0 // a table in another form: its numbers have an unknown unit
			continue
		}
		m := dfRow.FindStringSubmatch(line)
		if m == nil || unit == 0 {
			continue
		}
		k := kindOf(m[6], m[2], m[1])
		if k == "" {
			continue
		}
		i, seen := at[m[6]]
		if !seen {
			i = len(s.Filesystems)
			at[m[6]] = i
			s.Filesystems = append(s.Filesystems, Filesystem{Kind: k})
		}
		var n [3]uint64
		valid := true
		for j := range n {
			v, err := strconv.ParseUint(m[3+j], 10, 64)
			valid = valid && err == nil && v < (1<<57)/unit
			n[j] = v * unit
		}
		if !valid {
			continue
		}
		a := newAmount(n[0], n[1], n[2])
		if inodes {
			s.Filesystems[i].Inodes = a
		} else {
			s.Filesystems[i].Bytes = a
		}
	}
	if tables == 0 {
		return Snapshot{}, errors.New("the snapshot is neither sbxray disk diagnose --json nor df -PkT / df -PiT output")
	}
	return s, nil
}
