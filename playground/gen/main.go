// Command gen builds the browser playground into playground/dist:
//
//	go run ./playground/gen
//
// It compiles Nerve to WebAssembly, copies Go's wasm_exec.js, and writes
// index.html with every program in examples/ built in. The documentation goes
// into playground/dist/docs, so one folder holds the whole site.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/docs"
)

func main() {
	if err := build(); err != nil {
		fmt.Fprintln(os.Stderr, "playground:", err)
		os.Exit(1)
	}
}

func build() error {
	dist := filepath.Join("playground", "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		return err
	}

	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", filepath.Join(dist, "nerve.wasm"), "./cmd/nerve-wasm")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("building nerve.wasm: %w", err)
	}

	var wasmExec []byte
	var err error
	for _, p := range []string{"lib/wasm/wasm_exec.js", "misc/wasm/wasm_exec.js"} {
		if wasmExec, err = os.ReadFile(filepath.Join(runtime.GOROOT(), p)); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("finding wasm_exec.js in your Go install: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dist, "wasm_exec.js"), wasmExec, 0o644); err != nil {
		return err
	}

	files, err := filepath.Glob(filepath.Join("examples", "*.nrv"))
	if err != nil {
		return err
	}
	examples := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		examples[strings.TrimSuffix(filepath.Base(f), ".nrv")] = string(b)
	}
	js, err := json.Marshal(examples)
	if err != nil {
		return err
	}
	page, err := os.ReadFile(filepath.Join("playground", "index.html"))
	if err != nil {
		return err
	}
	out := strings.Replace(string(page), "/*EXAMPLES*/{}", string(js), 1)
	if out == string(page) {
		return fmt.Errorf("index.html has no /*EXAMPLES*/{} placeholder")
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte(out), 0o644); err != nil {
		return err
	}
	if err := docs.Build(filepath.Join(dist, "docs"), "../"); err != nil {
		return err
	}
	fmt.Printf("playground built in %s (%d examples), docs in %s\n", dist, len(examples), filepath.Join(dist, "docs"))
	return nil
}
