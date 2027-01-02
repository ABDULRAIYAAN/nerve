package interp

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// ServiceImpl is a running layer: the thing that actually does Fs.read_text,
// Clock.now and so on.
type ServiceImpl interface {
	Call(in *Interp, method string, at token.Pos, args []Value) (Value, error)
}

func newLayer(name string, args []Value) (ServiceImpl, error) {
	switch name {
	case "RealFs":
		return realFs{}, nil
	case "MemFs":
		return &memFs{files: map[string]string{}}, nil
	case "SystemClock":
		return systemClock{}, nil
	case "FixedClock":
		if len(args) != 1 {
			return nil, fmt.Errorf("FixedClock needs a start time, like FixedClock(1000)")
		}
		ms, ok := args[0].(int64)
		if !ok {
			return nil, fmt.Errorf("FixedClock needs an int time in milliseconds, got %s", TypeName(args[0]))
		}
		return &fixedClock{now: ms}, nil
	case "SystemRandom":
		return &randomLayer{r: rand.New(rand.NewSource(time.Now().UnixNano()))}, nil
	case "SeededRandom":
		if len(args) != 1 {
			return nil, fmt.Errorf("SeededRandom needs a seed, like SeededRandom(42)")
		}
		seed, ok := args[0].(int64)
		if !ok {
			return nil, fmt.Errorf("SeededRandom needs an int seed, got %s", TypeName(args[0]))
		}
		return &randomLayer{r: rand.New(rand.NewSource(seed))}, nil
	case "RealEnv":
		return realEnv{}, nil
	case "FakeEnv":
		if len(args) != 1 {
			return nil, fmt.Errorf("FakeEnv needs a map, like FakeEnv({\"HOME\": \"/tmp\"})")
		}
		m, ok := args[0].(*Map)
		if !ok {
			return nil, fmt.Errorf("FakeEnv needs a map, got %s", TypeName(args[0]))
		}
		return fakeEnv{m: m}, nil
	}
	if len(args) > 0 {
		return nil, fmt.Errorf("%s doesn't take arguments", name)
	}
	return nil, fmt.Errorf("unknown layer %s", name)
}

func ioErr(at token.Pos, name, msg string) Value {
	return &ErrorValue{Name: name, Msg: msg, At: at}
}

// ---------- Fs ----------

type realFs struct{}

func (realFs) Call(in *Interp, m string, at token.Pos, args []Value) (Value, error) {
	path, err := argStr("Fs."+m, at, args, 0)
	if err != nil {
		return nil, err
	}
	in.order.disk = true
	switch m {
	case "read_text":
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return ioErr(at, "NotFound", path), nil
		}
		if err != nil {
			return ioErr(at, "IoError", err.Error()), nil
		}
		return string(b), nil
	case "write_text", "append_text":
		text, err := argStr("Fs."+m, at, args, 1)
		if err != nil {
			return nil, err
		}
		flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if m == "append_text" {
			flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		f, err := os.OpenFile(path, flags, 0o644)
		if err != nil {
			return ioErr(at, "IoError", err.Error()), nil
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			return ioErr(at, "IoError", err.Error()), nil
		}
		return Nil{}, nil
	case "exists":
		_, err := os.Stat(path)
		return err == nil, nil
	case "delete":
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return ioErr(at, "NotFound", path), nil
		}
		if err != nil {
			return ioErr(at, "IoError", err.Error()), nil
		}
		return Nil{}, nil
	case "list":
		entries, err := os.ReadDir(path)
		if errors.Is(err, fs.ErrNotExist) {
			return ioErr(at, "NotFound", path), nil
		}
		if err != nil {
			return ioErr(at, "IoError", err.Error()), nil
		}
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		return strList(names), nil
	}
	return nil, rtErr(at, "Fs has no operation '%s'", m)
}

type memFs struct {
	files map[string]string
}

func cleanPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	return strings.TrimSuffix(p, "/")
}

// isFolder reports whether path is a folder: one that holds a file, or the
// current one. MemFs keeps no list of folders.
func (f *memFs) isFolder(path string) bool {
	if path == "" || path == "." {
		return true
	}
	for name := range f.files {
		if strings.HasPrefix(name, path+"/") {
			return true
		}
	}
	return false
}

func (f *memFs) Call(in *Interp, m string, at token.Pos, args []Value) (Value, error) {
	path, err := argStr("Fs."+m, at, args, 0)
	if err != nil {
		return nil, err
	}
	path = cleanPath(path)
	switch m {
	case "read_text", "write_text", "append_text", "delete":
		if f.isFolder(path) { // like the real disk
			return ioErr(at, "IoError", path+" is a folder"), nil
		}
	}
	switch m {
	case "read_text":
		s, ok := f.files[path]
		if !ok {
			return ioErr(at, "NotFound", path), nil
		}
		return s, nil
	case "write_text", "append_text":
		text, err := argStr("Fs."+m, at, args, 1)
		if err != nil {
			return nil, err
		}
		if m == "append_text" {
			f.files[path] += text
		} else {
			f.files[path] = text
		}
		return Nil{}, nil
	case "exists":
		_, ok := f.files[path]
		return ok || f.isFolder(path), nil
	case "delete":
		if _, ok := f.files[path]; !ok {
			return ioErr(at, "NotFound", path), nil
		}
		delete(f.files, path)
		return Nil{}, nil
	case "list":
		prefix := path + "/"
		if path == "" || path == "." {
			prefix = ""
		}
		seen := map[string]bool{}
		for name := range f.files {
			if strings.HasPrefix(name, prefix) {
				rest := strings.TrimPrefix(name, prefix)
				if i := strings.Index(rest, "/"); i >= 0 {
					rest = rest[:i]
				}
				seen[rest] = true
			}
		}
		if len(seen) == 0 && prefix != "" {
			return ioErr(at, "NotFound", path), nil
		}
		names := make([]string, 0, len(seen))
		for n := range seen {
			names = append(names, n)
		}
		sort.Strings(names)
		return strList(names), nil
	}
	return nil, rtErr(at, "Fs has no operation '%s'", m)
}

// ---------- Clock ----------

type systemClock struct{}

func (systemClock) Call(in *Interp, m string, at token.Pos, args []Value) (Value, error) {
	switch m {
	case "now":
		return time.Now().UnixMilli(), nil
	case "sleep":
		ms, ok := args[0].(int64)
		if !ok || ms < 0 {
			return nil, rtErr(at, "Clock.sleep needs a positive int of milliseconds")
		}
		in.order.slept = true
		if in.sched != nil {
			return Nil{}, in.sched.sleep(nil, ms)
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		return Nil{}, nil
	}
	return nil, rtErr(at, "Clock has no operation '%s'", m)
}

type fixedClock struct {
	now int64
}

func (c *fixedClock) Call(in *Interp, m string, at token.Pos, args []Value) (Value, error) {
	switch m {
	case "now":
		return c.now, nil
	case "sleep":
		ms, ok := args[0].(int64)
		if !ok || ms < 0 {
			return nil, rtErr(at, "Clock.sleep needs a positive int of milliseconds")
		}
		if in.sched != nil {
			return Nil{}, in.sched.sleep(c, ms)
		}
		c.now += ms
		return Nil{}, nil
	}
	return nil, rtErr(at, "Clock has no operation '%s'", m)
}

// ---------- Random ----------

type randomLayer struct {
	r *rand.Rand
}

func (l *randomLayer) Call(in *Interp, m string, at token.Pos, args []Value) (Value, error) {
	switch m {
	case "int":
		lo, ok1 := args[0].(int64)
		hi, ok2 := args[1].(int64)
		if !ok1 || !ok2 {
			return nil, rtErr(at, "Random.int needs two ints")
		}
		if hi < lo {
			return nil, rtErr(at, "Random.int(%d, %d): hi is smaller than lo", lo, hi)
		}
		span := uint64(hi - lo)
		if span == ^uint64(0) {
			return int64(l.r.Uint64()), nil
		}
		return lo + int64(l.r.Uint64()%(span+1)), nil
	case "float":
		return l.r.Float64(), nil
	case "choice":
		list, ok := args[0].(*List)
		if !ok {
			return nil, rtErr(at, "Random.choice needs a list")
		}
		if len(list.Items) == 0 {
			return ioErr(at, "Empty", "Random.choice of an empty list"), nil
		}
		return list.Items[l.r.Intn(len(list.Items))], nil
	case "shuffle":
		list, ok := args[0].(*List)
		if !ok {
			return nil, rtErr(at, "Random.shuffle needs a list")
		}
		items := append([]Value(nil), list.Items...)
		l.r.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
		return &List{Items: items}, nil
	}
	return nil, rtErr(at, "Random has no operation '%s'", m)
}

// ---------- Env ----------

type realEnv struct{}

func (realEnv) Call(in *Interp, m string, at token.Pos, args []Value) (Value, error) {
	name, err := argStr("Env.get", at, args, 0)
	if err != nil {
		return nil, err
	}
	if v, ok := os.LookupEnv(name); ok {
		return v, nil
	}
	return Nil{}, nil
}

type fakeEnv struct {
	m *Map
}

func (e fakeEnv) Call(in *Interp, m string, at token.Pos, args []Value) (Value, error) {
	name, err := argStr("Env.get", at, args, 0)
	if err != nil {
		return nil, err
	}
	if v, ok := e.m.Get(name); ok {
		return v, nil
	}
	return Nil{}, nil
}
