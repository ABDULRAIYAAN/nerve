// Package bytecode turns a Nerve syntax tree into instructions for a stack
// machine. The machine itself lives in internal/interp (vm.go).
//
// Every instruction works on a stack of values. `a + 2` becomes:
//
//	local  a      push the variable a
//	const  2      push the number 2
//	add           pop both, push the sum
//
// The point of compiling is to do work once that the tree-walker repeats on
// every step: finding out which variable a name means, which kind of node
// this is, and where a branch goes.
package bytecode

import (
	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Op is what an instruction does.
type Op uint8

const (
	// Values
	Const Op = iota // push Consts[A]
	Nil             // push nil
	Pop             // drop the top value
	Swap            // swap the top two values
	Pick            // push a copy of the value A places below the top
	Put             // pop a value and write it over the one A places below the new top

	// Variables. For loads, B-1 is the fallback in Chains when the variable
	// may not be set yet (0 means it always is).
	Local     // push local slot A
	Cell      // push captured variable A of this function
	Free      // push captured variable A of a function around this one
	Global    // push top-level variable A
	SetLocal  // pop into local slot A
	SetCell   // pop into captured variable A
	SetFree   // pop into captured variable A of the function around this branch
	SetGlobal // pop into top-level variable A

	// Operators
	Add
	Sub
	Mul
	Div
	Mod
	Eq
	NotEq
	Lt
	LtEq
	Gt
	GtEq
	In
	Neg // B is the operand's position in Extra
	Not // B is the operand's position in Extra

	// Building values
	List   // pop A values, push a list
	Map    // push an empty map
	MapKey // check that the top value can be a map key
	MapSet // pop a value and a key into the map below them
	Show   // turn the top value into text
	Concat // pop A texts, push them joined

	// Parts of values
	Index    // pop an index and a value, push value[index]
	SetIndex // pop an index, a value and the new item: value[index] = item
	Attr     // replace the top value with its .name (A in Consts)
	SetAttr  // pop a value and the new field: value.name = field

	// Flow
	Jump        // go to A
	JumpIfFalse // pop a condition (B says which kind, for errors), go to A if false
	And         // if the top is false go to A, otherwise pop it
	Or          // if the top is true go to A, otherwise pop it
	AndRight    // check that the right side of `and` is a bool
	OrRight     // check that the right side of `or` is a bool
	Coalesce    // `??`: if the top is a value go to A, if it's nil or an error pop it
	Step        // count one step, for the playground's limit
	Iter        // replace the top value with an iterator over it
	RangeIter   // for `for i in range(...)` with A arguments: skip building the list, go to B
	Next        // push the next item, or drop the iterator and go to A

	// Functions
	Closure    // push Fns[A] as a function value
	Call       // call with A arguments
	CallKw     // call with A arguments plus the named ones in Kwargs[B]
	Method     // look up .name (A in Consts, B in Methods), push the function and its receiver
	CallMethod // like Call, for a function pushed by Method
	Return     // pop a value and return it
	End        // the end of the code: return nil
	Discard    // pop the value of a statement; an unhandled error stops the program
	Try        // `?`: if the top is an error, return it
	Fail       // push the error named Consts[A]; B is 1 if a message is on the stack

	// Asserts
	AssertCmp  // compare the top two with operator B; if true go to A, else push "l op r is false"
	AssertTrue // pop a condition; if true go to A, else push why not
	AssertFail // stop with an assertion failure; A says how to build the message

	// Services
	ProvideBegin // push an empty provide frame
	ProvideLayer // pop B args, start layer Consts[A] and add it to the frame
	ProvideNamed // like ProvideLayer, and push the layer for `as name`
	ProvideEnter // pop the frame and switch to it
	ProvideExit  // go back to the services from before the provide

	// Fork runs the branches in Forks[B]. If one of them returned, its value
	// is pushed for the Return that follows; otherwise go to A.
	Fork

	// Patterns. Each pops a value and goes to A if it doesn't match.
	PatBind   // anything but an error; keeps the value when it matches
	PatLit    // equal to Consts[B]
	PatNil    // equal to nil
	PatName   // an error or struct named Consts[B]
	PatStruct // a struct that fits Structs[B]
	Field     // replace a struct with its field number A
	Unset     // forget local slot A
	IfUnset   // go to A if local slot B is not set

	// Declarations: push the value for Decls[A]
	Struct
	Service
	Layer
	Import
	ImportName // push name B of import Decls[A] from the module on top

	Raise // stop with the runtime error Consts[A]
)

var opNames = [...]string{
	Const: "const", Nil: "nil", Pop: "pop", Swap: "swap", Pick: "pick", Put: "put",
	Local: "local", Cell: "cell", Free: "free", Global: "global",
	SetLocal: "set local", SetCell: "set cell", SetFree: "set free", SetGlobal: "set global",
	Add: "add", Sub: "sub", Mul: "mul", Div: "div", Mod: "mod",
	Eq: "eq", NotEq: "not eq", Lt: "lt", LtEq: "lt eq", Gt: "gt", GtEq: "gt eq", In: "in", Neg: "neg", Not: "not",
	List: "list", Map: "map", MapKey: "map key", MapSet: "map set", Show: "show", Concat: "concat",
	Index: "index", SetIndex: "set index", Attr: "attr", SetAttr: "set attr",
	Jump: "jump", JumpIfFalse: "jump if false", And: "and", Or: "or", AndRight: "and right", OrRight: "or right",
	Coalesce: "coalesce", Step: "step", Iter: "iter", RangeIter: "range iter", Next: "next",
	Closure: "closure", Call: "call", CallKw: "call named", Method: "method", CallMethod: "call method",
	Return: "return", End: "end", Discard: "discard", Try: "try", Fail: "fail",
	AssertCmp: "assert cmp", AssertTrue: "assert true", AssertFail: "assert fail",
	ProvideBegin: "provide begin", ProvideLayer: "provide layer", ProvideNamed: "provide named", ProvideEnter: "provide enter", ProvideExit: "provide exit",
	Fork:    "fork",
	PatBind: "pat bind", PatLit: "pat lit", PatNil: "pat nil", PatName: "pat name", PatStruct: "pat struct",
	Field: "field", Unset: "unset", IfUnset: "if unset",
	Struct: "struct", Service: "service", Layer: "layer", Import: "import", ImportName: "import name",
	Raise: "raise",
}

func (o Op) String() string { return opNames[o] }

// Instr is one instruction. What A and B mean depends on the Op.
type Instr struct {
	Op   Op
	A, B int32
}

// Conds are the kinds of condition JumpIfFalse can name in an error (its B).
var Conds = [...]string{"if", "elif", "while", "case guard"}

// How AssertFail builds its message (its A).
const (
	AssertDetail    = iota // the detail on top is the message
	AssertBoth             // the message is on top of the detail: "message (detail)"
	AssertOnlyGiven        // the message is on top; the detail is not shown
)

// Methods lists the methods with a direct path in the VM that doesn't build a
// function value for every call. Method's B is an index here; 0 means none.
var Methods = [...]string{"", "push", "pop", "contains", "get"}

var methodIndex = map[string]int32{}

func init() {
	for i, name := range Methods {
		methodIndex[name] = int32(i)
	}
}

// Kind is what a piece of code is for.
type Kind uint8

const (
	Function  Kind = iota
	Toplevel       // a file's top-level code
	TestBody       // a test block
	LayerBody      // the variables and methods of a layer
	Expr           // one expression: a field default or a property test's generator
	Branch         // a branch of race or parallel; its variables belong to the code around it
)

// RefKind says where a variable lives.
type RefKind uint8

const (
	RefLocal  RefKind = iota // a stack slot of this function
	RefCell                  // a variable of this function that inner functions use too
	RefFree                  // a variable of a function around this one
	RefGlobal                // a top-level variable
)

// Ref is a variable, resolved.
type Ref struct {
	Kind  RefKind
	Index int32
}

// CellVar is a variable that inner functions use. It can't live on the stack,
// because the inner function may outlive the call.
type CellVar struct {
	Name  string
	Param int // the parameter it starts as, or -1
}

// TypeCode is a written type the VM can check without comparing names.
type TypeCode uint8

const (
	TypeOther TypeCode = iota // needs the full check
	TypeAny                   // no type written
	TypeInt
	TypeFloat
	TypeStr
	TypeBool
	TypeList
	TypeMap
)

// StructPat is a struct pattern such as User(n, age=a).
type StructPat struct {
	Name   string
	Fields int // how many unnamed patterns it lists
}

// StructDecl is a struct with its field defaults compiled (nil if none).
type StructDecl struct {
	Decl     *ast.Struct
	Defaults []*Fn
}

// LayerDecl is a layer with its body compiled.
type LayerDecl struct {
	Decl *ast.Layer
	Body *Fn
}

// ForkCode is a race or parallel block with its branches compiled.
type ForkCode struct {
	Stmt     *ast.Fork
	Branches []*Fn
}

// Fn is the code of one function, test, layer body, branch or file.
type Fn struct {
	Name string
	Kind Kind
	Def  *ast.Def // only for Function

	Code []Instr
	Pos  []token.Pos // where each instruction comes from, for error messages

	Consts  []any
	Extra   []token.Pos // second positions, for operators that can fail in two places
	Chains  [][]Ref     // where else to look when a variable isn't set yet
	Kwargs  [][]string
	Structs []StructPat
	Decls   []any // *StructDecl, *LayerDecl, *ast.Service or *ast.Import
	Fns     []*Fn // functions defined inside this one
	Forks   []ForkCode

	Params     int
	ParamTypes []TypeCode
	RetType    TypeCode
	Locals     int       // stack slots for variables, parameters first
	SlotNames  []string  // what the slots are called, for Disassemble
	Cells      []CellVar // variables that inner functions use
	Captures   []Ref     // for each Free variable: where the enclosing function has it
	MaxStack   int       // how far the code can push beyond its variables
}

// Test is a compiled test block: its body and one generator per binder.
type Test struct {
	Body *Fn
	Gens []*Fn
}

// Program is a compiled file.
type Program struct {
	Globals []string // names of the top-level variables the code uses
	Top     *Fn
	Tests   map[*ast.Test]*Test
}
