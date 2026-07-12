package costs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileReader(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	tests := []struct {
		name  string
		path  string
		want  float64
		known bool
	}{
		{"bare number", write("a", "3.50"), 3.5, true},
		{"json object", write("b", `{"cost": 12.25}`), 12.25, true},
		{"trailing token in a log", write("c", "spend so far 8.10\n"), 8.10, true},
		{"empty file", write("d", "   \n"), 0, false},
		{"garbage", write("e", "not a number"), 0, false},
		{"missing file", filepath.Join(dir, "nope"), 0, false},
		{"no path", "", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, known := FileReader{Path: tt.path}.Read()
			if known != tt.known || (known && got != tt.want) {
				t.Fatalf("Read() = (%v, %v), want (%v, %v)", got, known, tt.want, tt.known)
			}
		})
	}
}
