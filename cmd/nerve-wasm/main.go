//go:build js && wasm

// Command nerve-wasm is Nerve compiled to WebAssembly for the browser
// playground. It exposes one JavaScript function:
//
//	nerveRun(source, mode, seed) -> Promise<{output, ok}>
//
// where mode is "run", "test", "check" or "fmt".
package main

import (
	"syscall/js"

	"github.com/ABDULRAIYAAN/nerve/internal/runner"
	"github.com/ABDULRAIYAAN/nerve/internal/version"
)

func main() {
	js.Global().Set("nerveRun", js.FuncOf(func(this js.Value, args []js.Value) any {
		src, mode, seed := "", "run", int64(1)
		if len(args) > 0 {
			src = args[0].String()
		}
		if len(args) > 1 {
			mode = args[1].String()
		}
		if len(args) > 2 {
			seed = int64(args[2].Int())
		}
		// Run in a goroutine and hand back a Promise, so Clock.sleep and long
		// runs don't block the JavaScript event loop.
		executor := js.FuncOf(func(this js.Value, p []js.Value) any {
			resolve := p[0]
			go func() {
				r := runner.Run(src, mode, seed)
				resolve.Invoke(map[string]any{"output": r.Output, "ok": r.OK})
			}()
			return nil
		})
		return js.Global().Get("Promise").New(executor)
	}))
	js.Global().Set("nerveVersion", version.Version)
	select {}
}
