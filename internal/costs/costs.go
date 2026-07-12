// Package costs reads an agent's cumulative spend from a file it writes to.
package costs

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
)

// Reader returns the cumulative cost and whether a value was available.
type Reader interface {
	Read() (cost float64, known bool)
}

// FileReader accepts either a bare number or a JSON object with a "cost" field.
// As a fallback it takes the last whitespace-separated token, so an append-only
// log ending in a number still works.
type FileReader struct{ Path string }

func (r FileReader) Read() (float64, bool) {
	if r.Path == "" {
		return 0, false
	}
	raw, err := os.ReadFile(r.Path)
	if err != nil {
		return 0, false
	}
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return 0, false
	}

	var obj struct {
		Cost *float64 `json:"cost"`
	}
	if json.Unmarshal([]byte(s), &obj) == nil && obj.Cost != nil {
		return *obj.Cost, true
	}

	fields := strings.Fields(s)
	if v, err := strconv.ParseFloat(fields[len(fields)-1], 64); err == nil {
		return v, true
	}
	return 0, false
}

// Static is a fixed cost, used in tests.
type Static struct {
	Cost  float64
	Known bool
}

func (s Static) Read() (float64, bool) { return s.Cost, s.Known }
