package interp

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkEngines runs each program in bench/ on both engines:
//
//	go test ./internal/interp -run xxx -bench Engines
//
// The VM's time includes compiling the program.
func BenchmarkEngines(b *testing.B) {
	files, err := filepath.Glob("../../bench/*.nrv")
	if err != nil || len(files) == 0 {
		b.Fatal("no programs in bench/", err)
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			b.Fatal(err)
		}
		prog := mustParse(b, string(src))
		name := strings.TrimSuffix(filepath.Base(file), ".nrv")
		for _, engine := range []struct {
			name string
			make func(io.Writer) *Interp
		}{{"tree", New}, {"vm", NewVM}} {
			b.Run(name+"/"+engine.name, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if err := engine.make(io.Discard).Run(prog); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
