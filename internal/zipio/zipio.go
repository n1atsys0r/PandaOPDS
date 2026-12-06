// Package zipio reads ZIP archives with an adaptive read-ahead window.
//
// archive/zip requests member bytes through io.ReaderAt in small slices: the
// flate decompressor buffers 4 KiB at a time, so extracting one multi-megabyte
// page issues more than a thousand 4 KiB reads. On a local disk the page cache
// absorbs this, but on a FUSE/cloud mount each read can become a network round
// trip. Wrapping the archive file in ReadAt collapses sequential reads into
// windowed reads.
//
// The window starts small and doubles while a read continues exactly where the
// previous window ended, so a page extracted sequentially escalates to a few
// large reads. A jump (the next ZIP member, the central directory) resets the
// window: probing only the header of every member stays cheap, because the
// alternative - one maximum-size window per member - would transfer far more
// data than the headers need.
//
// Sequential extraction reads at most about twice the member size (window
// growth overshoot) in exchange for five to a hundred times fewer reads on a
// latency-bound mount; header probes read one initial window per member.
package zipio

import (
	"archive/zip"

	"errors"
	"io"
	"os"
)

const (
	// DefaultInitialWindow is the first window size after a jump. It matches
	// the amount of compressed data a page header needs, so probing every member
	// costs one read per member instead of a full window.
	DefaultInitialWindow = 32 << 10
	// DefaultMaxWindow caps the growth of sequential read-ahead.
	DefaultMaxWindow = 1 << 20
)

var errNegativeOffset = errors.New("zipio: negative offset")

// ReadAt wraps an io.ReaderAt with an adaptive read-ahead buffer.
type ReadAt struct {
	src     io.ReaderAt
	size    int64
	initial int
	max     int
	window  int
	buf     []byte
	base    int64
	n       int
}

// NewReadAt returns a read-ahead wrapper for src, which serves at most size
// bytes. A non-positive maxWindow falls back to DefaultMaxWindow; the initial
// window is min(DefaultInitialWindow, maxWindow).
func NewReadAt(src io.ReaderAt, size int64, maxWindow int) *ReadAt {
	if maxWindow <= 0 {
		maxWindow = DefaultMaxWindow
	}
	initial := DefaultInitialWindow
	if maxWindow < initial {
		initial = maxWindow
	}
	return &ReadAt{src: src, size: size, initial: initial, max: maxWindow, window: initial}
}

// ReadAt implements io.ReaderAt.
func (r *ReadAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errNegativeOffset
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= r.size {
		return 0, io.EOF
	}
	if len(p) > r.max {
		// Larger than any window: read through directly.
		return readFull(r.src, p, off)
	}
	if err := r.ensure(off, len(p)); err != nil {
		return 0, err
	}
	n := copy(p, r.buf[off-r.base:r.n])
	if n < len(p) {
		// The window could not cover the request (capped window or end of the
		// source): read the remainder directly.
		got, err := readFull(r.src, p[n:], off+int64(n))
		return n + got, err
	}
	return n, nil
}

func (r *ReadAt) covers(off int64, length int) bool {
	return r.n > 0 && off >= r.base && off-r.base+int64(length) <= int64(r.n)
}

// ensure buffers [off, off+length). A read that continues an existing window,
// or extends past its end, appends more data and doubles the target so
// sequential extraction needs a handful of reads. A jump (another member or the
// central directory) starts over at the initial window so header probes stay
// small.
func (r *ReadAt) ensure(off int64, length int) error {
	for !r.covers(off, length) {
		base, buffered, window := r.base, r.n, r.window
		var err error
		switch {
		case buffered > 0 && off >= base && off < base+int64(buffered):
			r.window = nextWindow(r.window, r.max, off-base+int64(length))
			if base+int64(r.window) <= base+int64(buffered) {
				// Already at the maximum window: slide forward instead of appending.
				err = r.fill(off, int64(length))
			} else {
				err = r.extend()
			}
		case buffered > 0 && off == base+int64(buffered):
			r.window = nextWindow(r.window, r.max, int64(length))
			err = r.fill(off, int64(length))
		default:
			r.window = r.initial
			err = r.fill(off, int64(length))
		}
		if err != nil {
			return err
		}
		if r.base == base && r.n == buffered && r.window == window {
			// The source is exhausted; ReadAt reports the short read.
			return nil
		}
	}
	return nil
}

// nextWindow doubles the target window until it can satisfy need, capped at max.
func nextWindow(window, max int, need int64) int {
	next := window * 2
	if next < window {
		next = max
	}
	if int64(next) < need {
		next = int(need)
	}
	if next > max {
		next = max
	}
	return next
}

// fill replaces the buffer with the window that starts at off.
func (r *ReadAt) fill(off, length int64) error {
	want := int64(r.window)
	if length > want {
		want = length
	}
	if remaining := r.size - off; remaining < want {
		want = remaining
	}
	if want <= 0 {
		r.base, r.n = off, 0
		return nil
	}
	if int64(cap(r.buf)) < want {
		r.buf = make([]byte, want)
	}
	n, err := readFull(r.src, r.buf[:want], off)
	if err != nil && n == 0 {
		return err
	}
	r.base, r.n = off, n
	return nil
}

// extend appends bytes after the buffered window up to the current target.
func (r *ReadAt) extend() error {
	target := r.base + int64(r.window)
	if target > r.size {
		target = r.size
	}
	need := int(target - (r.base + int64(r.n)))
	if need <= 0 {
		return nil
	}
	if cap(r.buf) < r.n+need {
		buf := make([]byte, r.n+need)
		copy(buf, r.buf[:r.n])
		r.buf = buf
	}
	got, err := readFull(r.src, r.buf[r.n:r.n+need], r.base+int64(r.n))
	r.n += got
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// readFull fills p from src at off, following io.ReaderAt's partial-read rules.
func readFull(src io.ReaderAt, p []byte, off int64) (int, error) {
	total := 0
	for total < len(p) {
		n, err := src.ReadAt(p[total:], off+int64(total))
		total += n
		if err != nil {
			if errors.Is(err, io.EOF) && total >= len(p) {
				return total, nil
			}
			return total, err
		}
		if n == 0 {
			return total, io.ErrNoProgress
		}
	}
	return total, nil
}

// NewReader opens a ZIP archive through a read-ahead wrapper around at.
func NewReader(at io.ReaderAt, size int64) (*zip.Reader, error) {
	return zip.NewReader(NewReadAt(at, size, DefaultMaxWindow), size)
}

// Open opens path as a read-ahead ZIP reader. The returned function closes the
// underlying file.
func Open(path string) (*zip.Reader, func() error, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	zr, err := NewReader(f, st.Size())
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return zr, f.Close, nil
}
