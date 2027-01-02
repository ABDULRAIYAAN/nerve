package interp

import (
	"bytes"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/bytecode"
	"github.com/ABDULRAIYAAN/nerve/internal/check"
	"github.com/ABDULRAIYAAN/nerve/internal/fuzzing"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
	"github.com/ABDULRAIYAAN/nerve/internal/types"
)

// startPrograms are the programs in the repo and the tricky ones.
func startPrograms() []string {
	out := fuzzing.Programs()
	var tricky []string
	for _, src := range trickyPrograms {
		tricky = append(tricky, src)
	}
	sort.Strings(tricky)
	return append(out, tricky...)
}

// FuzzPrograms takes a program, changes a few words and sends the result
// through every stage. Nothing may crash, every error must point at a real
// place, and both engines must do the same.
func FuzzPrograms(f *testing.F) {
	programs := startPrograms()
	for i := range programs {
		f.Add(uint16(i), []byte("some bytes that change it"))
	}
	f.Fuzz(func(t *testing.T, which uint16, edits []byte) {
		if len(edits) > 60 {
			edits = edits[:60]
		}
		checkPipeline(t, fuzzing.Edit(startProgram(programs, which), edits))
	})
}

// startProgram returns one of programs, or a random one for a higher number.
func startProgram(programs []string, which uint16) string {
	if int(which) < len(programs) {
		return programs[which]
	}
	g := &progGen{r: rand.New(rand.NewSource(int64(which)))}
	return g.program()
}

// FuzzWords does the same with programs made of random words.
func FuzzWords(f *testing.F) {
	f.Add([]byte{0})
	f.Add([]byte("a few bytes to start from"))
	f.Fuzz(func(t *testing.T, data []byte) { checkPipeline(t, fuzzing.Program(data)) })
}

func checkPipeline(t *testing.T, src string) {
	prog, err := parser.Parse(src)
	if err != nil {
		if bad := fuzzing.CheckError(src, err); bad != nil {
			t.Fatalf("%v\n%s", bad, src)
		}
		return
	}
	errs := append(check.Check(prog), types.Check(prog)...)
	for _, e := range errs {
		if bad := fuzzing.CheckError(src, e); bad != nil {
			t.Fatalf("%v\n%s", bad, src)
		}
	}
	if err := bytecode.VerifyProgram(bytecode.Compile(prog)); err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	bytecode.Disassemble(prog)

	// Nothing here may touch the real disk or wait for the real clock.
	for _, s := range []string{"RealFs", "SystemClock", "SystemRandom", "RealEnv"} {
		if strings.Contains(src, s) {
			return
		}
	}
	for _, tests := range []bool{false, true} {
		run := func(in *Interp, out *bytes.Buffer) outcome {
			in.MaxSteps, in.MaxMemory, in.Seed, in.Cases = 2000, 1<<20, 1, 5
			var o outcome
			provideFakes(in)
			if tests {
				o.results, o.err = in.RunTests(prog, "")
			} else {
				o.err = in.Run(prog)
			}
			o.out, o.steps, o.turns = out.String(), in.steps, in.order.turns
			return o
		}
		var treeOut, vmOut bytes.Buffer
		tree, vm := run(New(&treeOut), &treeOut), run(NewVM(&vmOut), &vmOut)
		if tree.String() != vm.String() {
			t.Fatalf("the engines disagree\n--- tree-walker\n%s\n--- vm\n%s\n--- program\n%s", tree, vm, src)
		}
	}
}

// provideFakes gives a program a fake for every built-in service.
func provideFakes(in *Interp) {
	impls := map[string]ServiceImpl{}
	impls["Fs"], _ = newLayer("MemFs", nil)
	impls["Clock"], _ = newLayer("FixedClock", []Value{int64(0)})
	impls["Random"], _ = newLayer("SeededRandom", []Value{int64(1)})
	impls["Env"], _ = newLayer("FakeEnv", []Value{NewMap()})
	in.providers = &providerFrame{impls: impls}
}
