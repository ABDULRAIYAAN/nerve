// Package services describes Nerve's built-in services and their layers.
//
// A service is something outside the program that a function can touch: the
// file system, the clock, randomness, environment variables. A function must
// declare the services it uses with `needs`, and code can swap in a different
// implementation (a layer) with `provide`.
//
// This package only holds the descriptions. The checker uses them to verify
// `needs` and `fails`; the interpreter implements them.
package services

// Method is one operation of a service.
type Method struct {
	Name  string
	Arity int      // number of arguments, -1 for "any"
	Fails []string // errors it can fail with
	Doc   string
}

// Service is a capability such as Fs.
type Service struct {
	Name    string
	Doc     string
	Methods map[string]Method
	Layers  []string // names of the layers that provide it
	Real    string   // the layer `nerve run` provides by default
}

// Layer is an implementation of a service.
type Layer struct {
	Name    string
	Service string
	Arity   int // arguments when used as Name(...) in provide; 0 means bare name
	MaxArgs int
	Doc     string
}

var All = map[string]*Service{}
var Layers = map[string]*Layer{}

func add(s *Service, layers ...*Layer) {
	All[s.Name] = s
	for _, l := range layers {
		l.Service = s.Name
		Layers[l.Name] = l
		s.Layers = append(s.Layers, l.Name)
	}
}

func methods(ms ...Method) map[string]Method {
	out := map[string]Method{}
	for _, m := range ms {
		out[m.Name] = m
	}
	return out
}

func init() {
	add(&Service{
		Name: "Fs",
		Doc:  "the file system",
		Real: "RealFs",
		Methods: methods(
			Method{Name: "read_text", Arity: 1, Fails: []string{"NotFound", "IoError"}, Doc: "read a whole file as text"},
			Method{Name: "write_text", Arity: 2, Fails: []string{"IoError"}, Doc: "write text to a file, replacing it"},
			Method{Name: "append_text", Arity: 2, Fails: []string{"IoError"}, Doc: "add text to the end of a file"},
			Method{Name: "exists", Arity: 1, Doc: "true if the file or folder exists"},
			Method{Name: "delete", Arity: 1, Fails: []string{"NotFound", "IoError"}, Doc: "delete a file"},
			Method{Name: "list", Arity: 1, Fails: []string{"NotFound", "IoError"}, Doc: "names of the files in a folder"},
		),
	},
		&Layer{Name: "RealFs", Doc: "the real disk"},
		&Layer{Name: "MemFs", Doc: "an empty in-memory file system, thrown away after the block"},
	)
	add(&Service{
		Name: "Clock",
		Doc:  "the current time",
		Real: "SystemClock",
		Methods: methods(
			Method{Name: "now", Arity: 0, Doc: "milliseconds since 1970"},
			Method{Name: "sleep", Arity: 1, Doc: "wait this many milliseconds"},
		),
	},
		&Layer{Name: "SystemClock", Doc: "the real clock"},
		&Layer{Name: "FixedClock", Arity: 1, MaxArgs: 1, Doc: "a clock stuck at the given time; sleep moves it forward instantly"},
	)
	add(&Service{
		Name: "Random",
		Doc:  "random numbers",
		Real: "SystemRandom",
		Methods: methods(
			Method{Name: "int", Arity: 2, Doc: "a random int from lo to hi, both included"},
			Method{Name: "float", Arity: 0, Doc: "a random float from 0 up to 1"},
			Method{Name: "choice", Arity: 1, Fails: []string{"Empty"}, Doc: "a random item of a list"},
			Method{Name: "shuffle", Arity: 1, Doc: "a shuffled copy of a list"},
		),
	},
		&Layer{Name: "SystemRandom", Doc: "real randomness"},
		&Layer{Name: "SeededRandom", Arity: 1, MaxArgs: 1, Doc: "repeatable randomness from a seed"},
	)
	add(&Service{
		Name: "Env",
		Doc:  "environment variables",
		Real: "RealEnv",
		Methods: methods(
			Method{Name: "get", Arity: 1, Doc: "the variable's value, or nil if it isn't set"},
		),
	},
		&Layer{Name: "RealEnv", Doc: "the real environment"},
		&Layer{Name: "FakeEnv", Arity: 1, MaxArgs: 1, Doc: "variables from a map, like FakeEnv({\"HOME\": \"/tmp\"})"},
	)
}

// Builtin is a built-in function that can fail (the checker needs to know).
var BuiltinFails = map[string][]string{
	"parse_int":   {"Malformed"},
	"parse_float": {"Malformed"},
}
