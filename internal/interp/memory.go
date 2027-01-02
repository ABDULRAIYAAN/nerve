package interp

import "github.com/ABDULRAIYAAN/nerve/internal/token"

// maxText is the longest text one operation may make. A program that asks for
// more has a mistake in it, and would only run out of memory.
const maxText = 1 << 30

// itemSize is about how many bytes a list needs for one item.
const itemSize = 16

// room counts a text or list of size bytes that is about to be made. A program
// that keeps doubling a text then stops with an error, instead of using up
// the memory of a browser tab.
func (in *Interp) room(at token.Pos, size int) error {
	err := in.fits(at, size)
	in.made += size
	return err
}

// fits is room without counting, for built-in functions and methods. What
// they return is counted by countResult.
func (in *Interp) fits(at token.Pos, size int) error {
	if in.MaxMemory > 0 && in.made+size > in.MaxMemory {
		return rtErr(at, "stopped after making %d MB of text and lists. Is there something that keeps growing?", in.MaxMemory>>20)
	}
	return nil
}

// fitsMany is fits for a text of count pieces of size bytes each, and extra
// bytes.
func (in *Interp) fitsMany(at token.Pos, count, size, extra int) error {
	if size > 0 && count > (maxText-min(extra, maxText))/size {
		return rtErr(at, "this would make a text of more than %d letters, which is too long", maxText)
	}
	return in.fits(at, count*size+extra)
}

// countResult counts what a built-in function or method returned.
func (in *Interp) countResult(v Value, err error, at token.Pos) (Value, error) {
	if err != nil || in.MaxMemory <= 0 {
		return v, err
	}
	size := 0
	switch x := v.(type) {
	case string:
		size = len(x)
	case *List:
		size = len(x.Items) * itemSize
	}
	if err := in.room(at, size); err != nil {
		return nil, err
	}
	return v, nil
}
