// Package loader reads a Nerve program and every file it imports.
//
// `import config` in main.nrv loads config.nrv from the same folder. Each
// module is read and parsed once, however many files import it, and a loop of
// imports (a imports b, b imports a) is an error.
package loader

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

// File is one parsed source file.
type File struct {
	Name string // module name: the file name without .nrv
	Path string
	Src  string
	Prog *ast.Program
}

// Project is a main file and everything it imports, directly or not.
type Project struct {
	Main    *File
	Modules map[string]*File
	Order   []string // modules in the order they must be checked: dependencies first
}

// Problem is an error in one of the project's files.
type Problem struct {
	File *File // nil if the error isn't tied to a file's source
	Path string
	Err  error
}

// Load reads path and every file it imports. On failure it returns the file
// and error to show.
func Load(path string) (*Project, *Problem) {
	main, p := readFile(path)
	if p != nil {
		return nil, p
	}
	pr := &Project{Main: main, Modules: map[string]*File{}}
	dir := filepath.Dir(path)
	state := map[string]int{} // 1 = loading, 2 = done
	var visit func(f *File, stack []string) *Problem
	visit = func(f *File, stack []string) *Problem {
		for _, s := range f.Prog.Stmts {
			im, ok := s.(*ast.Import)
			if !ok {
				continue
			}
			name := im.Module
			if name == main.Name {
				return &Problem{File: f, Path: f.Path, Err: diag.New("import error", im.At, "%s imports %s, the file being run, which makes a loop", f.Name, name)}
			}
			switch state[name] {
			case 2:
				continue
			case 1:
				loop := append(append([]string{}, stack...), name)
				return &Problem{File: f, Path: f.Path, Err: diag.New("import error", im.At, "these imports go round in a loop: %s", strings.Join(loop, " -> "))}
			}
			modPath := filepath.Join(dir, name+".nrv")
			if _, err := os.Stat(modPath); err != nil {
				return &Problem{File: f, Path: f.Path, Err: diag.New("import error", im.At, "can't find %s.nrv next to %s", name, filepath.Base(f.Path))}
			}
			mod, p := readFile(modPath)
			if p != nil {
				return p
			}
			state[name] = 1
			if p := visit(mod, append(append([]string{}, stack...), name)); p != nil {
				return p
			}
			state[name] = 2
			pr.Modules[name] = mod
			pr.Order = append(pr.Order, name)
		}
		return nil
	}
	if p := visit(main, []string{main.Name}); p != nil {
		return nil, p
	}
	return pr, nil
}

func readFile(path string) (*File, *Problem) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, &Problem{Path: path, Err: fmt.Errorf("can't read %s: %v", path, err)}
	}
	f := &File{Name: strings.TrimSuffix(filepath.Base(path), ".nrv"), Path: path, Src: string(b)}
	prog, err := parser.ParseFile(path, f.Src)
	if err != nil {
		return nil, &Problem{File: f, Path: path, Err: err}
	}
	f.Prog = prog
	return f, nil
}

// Locate returns the path and source of the file an error points into. An
// error in an imported file can surface while the main file runs.
func (p *Project) Locate(err error) (path, src string) {
	if e, ok := err.(*diag.Error); ok && e.Pos.File != "" {
		for _, f := range p.Modules {
			if f.Path == e.Pos.File {
				return f.Path, f.Src
			}
		}
	}
	return p.Main.Path, p.Main.Src
}

// Programs maps each module name to its parsed program.
func (p *Project) Programs() map[string]*ast.Program {
	out := map[string]*ast.Program{}
	for name, f := range p.Modules {
		out[name] = f.Prog
	}
	return out
}
