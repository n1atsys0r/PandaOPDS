package zipio

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"math/rand"
	"sync/atomic"
	"testing"
)

// ReadAt must be indistinguishable from the wrapped source, including partial
// reads and EOF behaviour, for any offset/length combination.
func TestReadAtMatchesSource(t *testing.T) {
	data := make([]byte, 5000)
	rand.New(rand.NewSource(7)).Read(data) //nolint:gosec // deterministic fixture
	source := bytes.NewReader(data)
	wrapped := NewReadAt(source, int64(len(data)), 64)

	lengths := []int{0, 1, 7, 64, 65, 100, 1000, 5000, 6000}
	for off := int64(-2); off < int64(len(data))+8; off += 37 {
		for _, length := range lengths {
			want := make([]byte, length)
			wantN, wantErr := source.ReadAt(want, off)
			got := make([]byte, length)
			gotN, gotErr := wrapped.ReadAt(got, off)
			if gotN != wantN || (gotErr == nil) != (wantErr == nil) {
				t.Fatalf("off=%d len=%d: got (%d,%v) want (%d,%v)", off, length, gotN, gotErr, wantN, wantErr)
			}
			if wantErr == nil && gotErr != nil || wantErr != nil && !errors.Is(gotErr, io.EOF) && errors.Is(wantErr, io.EOF) {
				t.Fatalf("off=%d len=%d: err=%v want=%v", off, length, gotErr, wantErr)
			}
			if !bytes.Equal(got[:gotN], want[:wantN]) {
				t.Fatalf("off=%d len=%d: data mismatch", off, length)
			}
		}
	}
}

// Probing only the header of each member must not transfer a full window per
// member: the window resets to its initial size after every jump.
func TestReadAtResetsWindowAfterJump(t *testing.T) {
	data := make([]byte, 1<<20)
	counter := &countingReaderAt{source: bytes.NewReader(data)}
	wrapped := NewReadAt(counter, int64(len(data)), 256<<10)
	header := make([]byte, 1<<10)
	for off := int64(0); off < int64(len(data)); off += 64 << 10 {
		if _, err := wrapped.ReadAt(header, off); err != nil {
			t.Fatalf("off=%d: %v", off, err)
		}
	}
	if limit := int64(16 * DefaultInitialWindow); counter.bytes > limit {
		t.Fatalf("header probes transferred %d bytes, want <= %d", counter.bytes, limit)
	}
}

// Sequential reads that continue where the window ends must advance the window
// instead of re-reading bytes already buffered.
func TestReadAtAdvancesWindowSequentially(t *testing.T) {
	data := make([]byte, 3*64)
	counter := &countingReaderAt{source: bytes.NewReader(data)}
	wrapped := NewReadAt(counter, int64(len(data)), 64)
	for off := 0; off < len(data); off += 8 {
		buf := make([]byte, 8)
		if _, err := wrapped.ReadAt(buf, int64(off)); err != nil {
			t.Fatalf("off=%d: %v", off, err)
		}
		if !bytes.Equal(buf, data[off:off+8]) {
			t.Fatalf("off=%d: data mismatch", off)
		}
	}
	if counter.calls != 3 {
		t.Fatalf("underlying reads=%d want one window per 64 bytes", counter.calls)
	}
}

// Extracting a stored page through the flate path must issue a handful of
// underlying reads rather than one per 4 KiB decompressor buffer.
func TestZipPageExtractionUsesFewUnderlyingReads(t *testing.T) {
	payload := make([]byte, 2<<20)
	rand.New(rand.NewSource(11)).Read(payload) //nolint:gosec // incompressible fixture
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	entry, err := zw.Create("001.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}

	raw := &countingReaderAt{source: bytes.NewReader(archive.Bytes())}
	plain, err := zip.NewReader(raw, int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(io.Discard, mustOpen(t, plain)); err != nil {
		t.Fatal(err)
	}
	baseline := raw.calls

	counted := &countingReaderAt{source: bytes.NewReader(archive.Bytes())}
	reader, err := NewReader(counted, int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(io.Discard, mustOpen(t, reader)); err != nil {
		t.Fatal(err)
	}
	if baseline < 100 {
		t.Fatalf("baseline reads=%d, fixture no longer exercises the small-read path", baseline)
	}
	if counted.calls > 12 {
		t.Fatalf("read-ahead reads=%d want <= 12 for a 2 MiB page (baseline %d)", counted.calls, baseline)
	}
	if counted.bytes > int64(archive.Len())*3/2 {
		t.Fatalf("read-ahead transferred %d bytes for a %d byte archive: read amplification", counted.bytes, archive.Len())
	}
}

func mustOpen(t *testing.T, reader *zip.Reader) io.ReadCloser {
	t.Helper()
	member, err := reader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	return member
}

type countingReaderAt struct {
	source io.ReaderAt
	calls  int
	bytes  int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	c.calls++
	n, err := c.source.ReadAt(p, off)
	atomic.AddInt64(&c.bytes, int64(n))
	return n, err
}
