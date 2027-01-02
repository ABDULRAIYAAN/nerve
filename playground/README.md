# Nerve playground

Nerve compiled to WebAssembly, running in the browser. The file system is in
memory and runs stop after a few million steps, so code in the page can't
touch the visitor's computer or freeze the tab.

Build it from the repo root:

```sh
go run ./playground/gen
```

That writes `playground/dist/` (`index.html`, `nerve.wasm`, `wasm_exec.js`),
with every program in `examples/` built into the page, and the documentation in
`playground/dist/docs/`. Serve the folder with
any static host:

```sh
cd playground/dist && python3 -m http.server 8000
```
