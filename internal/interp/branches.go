package interp

import (
	"errors"
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// This file runs race and parallel blocks, for both engines.
//
// Branches take turns: only one runs at a time, and it keeps its turn until
// it calls a service (or ends). Everything that waits is a service call, so
// branches overlap where it matters, and between two service calls a branch
// can't be interrupted. Who goes next is decided in one place, next(). That is
// what makes tests repeatable: a program takes turns in the order the
// branches are written, and a test run picks them from its seed.
//
// Each branch runs in a goroutine, because it can stop in the middle of Go
// code, such as a service called by a function given to xs.map(). The turn is
// handed from one goroutine to the next over a channel, so two of them never
// touch the interpreter at the same time.

// MaxBranches is how many branches may be running or waiting at once.
const MaxBranches = 10000

// branchSteps is how many steps starting a branch counts for, because it is
// about as much work as that many loop turns.
const branchSteps = 20

// errCancelled unwinds a branch whose result isn't wanted any more. It never
// leaves the branch.
var errCancelled = errors.New("cancelled")

// task is a running branch, or the code that started the outermost block.
type task struct {
	at    token.Pos
	run   func() (Value, error)
	block *block // the block it is a branch of
	waits *block // the block inside it that it is waiting for
	turn  chan struct{}

	started, ended, cancelled bool

	// The parts of Interp that belong to whoever has the turn. They are kept
	// here while it is someone else's.
	providers *providerFrame
	depth     int
	vm        *machine
}

// block is a race or parallel block being run.
type block struct {
	race     bool
	parent   *task
	branches []*task
	left     int  // branches that haven't ended
	over     bool // v and err are decided, and the other branches cancelled
	v        Value
	err      error
}

// scheduler decides whose turn it is. It exists while a block runs.
type scheduler struct {
	in        *Interp
	now       *task   // who has the turn
	ready     []*task // who could have it next, longest waiting first
	cancelled []*task // who needs it to stop, before anyone else
	asleep    []sleeper
	elapsed   int64 // how far sleeping has moved the test clocks, in ms
	live      int
}

// sleeper is a branch in Clock.sleep. With a test clock, until is in elapsed time.
type sleeper struct {
	t     *task
	clock *fixedClock // nil for the real clock
	until int64
	real  time.Time
}

// Turn says that a branch got to make a service call.
type Turn struct {
	Branch token.Pos
	Call   string
	At     token.Pos
}

// keepTurns is how many of the latest turns are kept to explain a failure.
const keepTurns = 10

// order is how branches take turns during one run.
type order struct {
	mix  bool // pick from seed, instead of in the order they are written
	seed int64
	rand *rand.Rand // made from seed when it is first needed

	choices bool   // there was a choice, so another order may go differently
	slept   bool   // something waited for the real clock
	disk    bool   // something used the real disk
	keep    bool   // remember turns, for a test that may fail
	turns   []Turn // the latest ones
}

// fork runs the branches of a block and waits until they have all ended. The
// value is what a `return` or `fail` in a branch gave, or nil if the code
// after the block should run.
func (in *Interp) fork(f *ast.Fork, run func(branch int) (Value, error)) (Value, error) {
	s := in.sched
	if s == nil {
		s = &scheduler{in: in, now: &task{started: true, turn: make(chan struct{}, 1)}}
		in.sched = s
		defer func() { in.sched = nil }()
	}
	if len(f.Branches) == 0 {
		return nil, nil
	}
	if s.live+len(f.Branches) > MaxBranches {
		return nil, rtErr(f.At, "too many branches at once (more than %d). Does a branch keep starting the same block again?", MaxBranches)
	}
	b := &block{race: f.Race, parent: s.now, left: len(f.Branches)}
	for i, br := range f.Branches {
		in.steps += branchSteps - 1
		if err := in.step(br.At); err != nil {
			return nil, err
		}
		t := &task{at: br.At, run: func() (Value, error) { return run(i) }, block: b, providers: in.providers, depth: in.depth}
		if in.vm != nil {
			t.vm = &machine{tests: in.vm.tests}
		}
		b.branches = append(b.branches, t)
	}
	s.live += len(b.branches)
	s.ready = append(s.ready, b.branches...)
	s.now.waits = b
	if err := s.wait(); err != nil {
		return nil, err
	}
	return b.v, b.err
}

// takeTurn is called right before a service call, to let other branches go
// first. It returns errCancelled if the branch must stop instead.
func (in *Interp) takeTurn(call string, at token.Pos) error {
	s := in.sched
	if s == nil {
		return nil
	}
	s.ready = append(s.ready, s.now)
	if err := s.wait(); err != nil {
		return err
	}
	if in.order.keep {
		turns := append(in.order.turns, Turn{Branch: s.now.at, Call: call, At: at})
		in.order.turns = turns[max(0, len(turns)-keepTurns):]
	}
	return nil
}

// sleep stops the current branch for some milliseconds, on a test clock or
// (when clock is nil) the real one.
func (s *scheduler) sleep(clock *fixedClock, ms int64) error {
	if ms <= 0 {
		return nil
	}
	sl := sleeper{t: s.now, clock: clock}
	if clock == nil {
		sl.real = time.Now().Add(time.Duration(ms) * time.Millisecond)
	} else if sl.until = s.elapsed + ms; sl.until < s.elapsed {
		sl.until = math.MaxInt64
	}
	s.asleep = append(s.asleep, sl)
	return s.wait()
}

// wait gives the turn to the next branch and comes back when this one gets it
// again. Whoever calls it has put itself in a list that next() looks at.
func (s *scheduler) wait() error {
	in, me := s.in, s.now
	me.providers, me.depth, me.vm = in.providers, in.depth, in.vm
	if t := s.next(); t != me {
		s.give(t)
		<-me.turn
	}
	s.resume(me)
	if me.cancelled {
		return errCancelled
	}
	return nil
}

func (s *scheduler) resume(t *task) {
	s.now = t
	s.in.providers, s.in.depth, s.in.vm = t.providers, t.depth, t.vm
}

// give hands the turn to t. The caller must not touch the interpreter after
// this until it gets the turn back.
func (s *scheduler) give(t *task) {
	if t.started {
		t.turn <- struct{}{}
		return
	}
	t.started, t.turn = true, make(chan struct{}, 1)
	go func() {
		s.resume(t)
		v, err := t.run()
		s.end(t, v, err)
		s.give(s.next())
	}()
}

// next picks who gets the turn. There is always someone: a branch is ready,
// asleep, or waiting for branches of its own.
func (s *scheduler) next() *task {
	if len(s.cancelled) > 0 {
		t := s.cancelled[0]
		s.cancelled = s.cancelled[1:]
		return t
	}
	s.wakeDue(time.Time{})
	if len(s.ready) == 0 {
		s.passTime()
	}
	i := 0
	if len(s.ready) > 1 {
		o := &s.in.order
		o.choices = true
		if o.mix {
			if o.rand == nil {
				o.rand = rand.New(rand.NewSource(o.seed))
			}
			i = o.rand.Intn(len(s.ready))
		}
	}
	t := s.ready[i]
	s.ready = append(s.ready[:i], s.ready[i+1:]...)
	return t
}

// passTime is called when every branch is asleep. It wakes the ones with the
// least time left. A test clock just moves forward; the real clock takes as
// long as it takes. Time never passes on a test clock while a branch has
// something to do, so how fast the computer is makes no difference.
func (s *scheduler) passTime() {
	first := -1
	for i, sl := range s.asleep {
		if first < 0 || sl.before(s.asleep[first]) {
			first = i
		}
	}
	wake := s.asleep[first]
	if wake.clock == nil {
		time.Sleep(time.Until(wake.real))
		s.wakeDue(wake.real)
		return
	}
	moved := map[*fixedClock]bool{}
	for _, sl := range s.asleep {
		if sl.clock != nil && !moved[sl.clock] {
			moved[sl.clock] = true
			sl.clock.now += wake.until - s.elapsed
		}
	}
	s.elapsed = wake.until
	s.wake(func(sl sleeper) bool { return sl.clock != nil && sl.until <= s.elapsed })
}

// wakeDue wakes the branches whose time on the real clock is up, or is up at
// the given time, earliest first.
func (s *scheduler) wakeDue(at time.Time) {
	if !s.in.order.slept || len(s.asleep) == 0 {
		return // nobody uses the real clock, so don't look at it
	}
	if now := time.Now(); now.After(at) {
		at = now
	}
	sort.SliceStable(s.asleep, func(i, j int) bool { return s.asleep[i].before(s.asleep[j]) })
	s.wake(func(sl sleeper) bool { return sl.clock == nil && !sl.real.After(at) })
}

func (s *scheduler) wake(due func(sleeper) bool) {
	var still []sleeper
	for _, sl := range s.asleep {
		if due(sl) {
			s.ready = append(s.ready, sl.t)
		} else {
			still = append(still, sl)
		}
	}
	s.asleep = still
}

// before reports whether a wakes earlier than b. Test clocks come first,
// because waiting for them takes no time.
func (a sleeper) before(b sleeper) bool {
	if a.clock == nil && b.clock == nil {
		return a.real.Before(b.real)
	}
	if a.clock != nil && b.clock != nil {
		return a.until < b.until
	}
	return a.clock != nil
}

// end records how a branch ended. The first to finish decides a race. In
// either kind of block, a branch that leaves it (with return, fail, ? or a
// mistake that stops the program) decides it at once.
func (s *scheduler) end(t *task, v Value, err error) {
	b := t.block
	t.ended = true
	s.live--
	b.left--
	if !b.over && (b.race || v != nil || err != nil) {
		b.v, b.err = v, err
		s.cancelBranches(b)
	}
	if b.left == 0 {
		s.wakeParent(b)
	}
}

func (s *scheduler) wakeParent(b *block) {
	b.parent.waits = nil
	if b.parent.cancelled {
		s.cancelled = append(s.cancelled, b.parent)
	} else {
		s.ready = append(s.ready, b.parent)
	}
}

func (s *scheduler) cancelBranches(b *block) {
	b.over = true
	for _, t := range b.branches {
		if !t.ended && !t.cancelled {
			s.cancel(t)
		}
	}
}

// cancel makes a branch stop where it is waiting. Nothing more of its code
// runs, so the service call it was about to make doesn't happen.
func (s *scheduler) cancel(t *task) {
	t.cancelled = true
	for i, r := range s.ready {
		if r == t {
			s.ready = append(s.ready[:i], s.ready[i+1:]...)
			break
		}
	}
	for i, sl := range s.asleep {
		if sl.t == t {
			s.asleep = append(s.asleep[:i], s.asleep[i+1:]...)
			break
		}
	}
	switch {
	case !t.started:
		t.ended = true
		s.live--
		t.block.left--
	case t.waits != nil:
		// It stops after the branches it started have stopped.
		inner := t.waits
		s.cancelBranches(inner)
		if inner.left == 0 {
			s.wakeParent(inner)
		}
	default:
		s.cancelled = append(s.cancelled, t)
	}
}
