package zstdseek

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"testing"
	"testing/iotest"

	"github.com/klauspost/compress/zstd"
)

// source is an in-memory file that counts seeks and records Close.
type source struct {
	*bytes.Reader
	seeks  int
	closed bool
}

func (s *source) Seek(offset int64, whence int) (int64, error) {
	s.seeks++
	return s.Reader.Seek(offset, whence)
}

func (s *source) Close() error { s.closed = true; return nil }

// sample returns n bytes that compress, but not to nothing.
func sample(n int) []byte {
	rng := rand.New(rand.NewPCG(1, 2)) // #nosec G404 -- test data
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(rng.IntN(16))
	}
	return b
}

func compress(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Compress(&buf, bytes.NewReader(raw)); err != nil {
		t.Fatalf("Compress: %v", err)
	}
	return buf.Bytes()
}

func open(t *testing.T, file []byte) (*Reader, *source) {
	t.Helper()
	src := &source{Reader: bytes.NewReader(file)}
	r, err := NewReader(src)
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r, src
}

func TestRoundtrip(t *testing.T) {
	t.Parallel()
	for _, size := range []int{0, 1, frameSize - 1, frameSize, frameSize + 1, 3*frameSize + 17} {
		raw := sample(size)
		file := compress(t, raw)
		r, src := open(t, file)
		if r.Size() != int64(size) {
			t.Errorf("size %d: Size = %d", size, r.Size())
		}
		if want := (size + frameSize - 1) / frameSize; len(r.rawEnds) != want {
			t.Errorf("size %d: %d frames, want %d", size, len(r.rawEnds), want)
		}
		src.seeks = 0
		got, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(got, raw) {
			t.Errorf("size %d: read %d bytes, %v", size, len(got), err)
		}
		if src.seeks > 1 {
			t.Errorf("size %d: sequential read seeked the source %d times, want at most 1", size, src.seeks)
		}

		// A decoder that knows nothing of the seek table reads it too.
		plain, err := zstd.NewReader(bytes.NewReader(file))
		if err != nil {
			t.Fatal(err)
		}
		got, err = io.ReadAll(plain)
		plain.Close()
		if err != nil || !bytes.Equal(got, raw) {
			t.Errorf("size %d: plain zstd read %d bytes, %v", size, len(got), err)
		}
	}
}

// Weights look like noise with an uneven byte distribution: no repeats, and
// still worth compressing.
func TestCompressesWithoutRepeats(t *testing.T) {
	t.Parallel()
	raw := sample(frameSize)
	for i, b := range sample(2 * frameSize)[frameSize:] {
		raw[i] += (b % 8) << 4 // seven random bits per byte
	}
	if got := len(compress(t, raw)); got > frameSize*9/10 {
		t.Errorf("compressed %d bytes to %d, want about 7/8", frameSize, got)
	}
}

func TestSeek(t *testing.T) {
	t.Parallel()
	raw := sample(2*frameSize + 100)
	r, _ := open(t, compress(t, raw))
	size := int64(len(raw))
	for _, tc := range []struct {
		offset int64
		whence int
		want   int64
	}{
		{frameSize, io.SeekStart, frameSize},
		{-20, io.SeekCurrent, frameSize - 10}, // after the 10-byte read below
		{-5, io.SeekEnd, size - 5},
		{0, io.SeekStart, 0},
		{2*frameSize - 1, io.SeekStart, 2*frameSize - 1},
		{0, io.SeekEnd, size},
		{size + 50, io.SeekStart, size + 50},
	} {
		pos, err := r.Seek(tc.offset, tc.whence)
		if err != nil || pos != tc.want {
			t.Fatalf("Seek(%d, %d) = %d, %v, want %d", tc.offset, tc.whence, pos, err, tc.want)
		}
		want := raw[min(pos, size):min(pos+10, size)]
		got, err := io.ReadAll(io.LimitReader(r, 10))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("read at %d = %v, %v, want %v", pos, got, err, want)
		}
	}
	if _, err := r.Seek(-1, io.SeekStart); err == nil {
		t.Error("negative seek accepted")
	}
	if _, err := r.Seek(0, 9); err == nil {
		t.Error("invalid whence accepted")
	}
}

// flaky is a source whose next Read fails when told to.
type flaky struct {
	source
	fail bool
}

func (f *flaky) Read(p []byte) (int, error) {
	if f.fail {
		f.fail = false
		n, _ := f.source.Read(p[:10])
		return n, io.ErrUnexpectedEOF
	}
	return f.source.Read(p)
}

// Any frame can be the first one read, and a failed read can be retried.
func TestStartAnywhereAndRetry(t *testing.T) {
	t.Parallel()
	raw := sample(3 * frameSize)
	file := compress(t, raw)
	for start := 0; start < len(raw); start += frameSize {
		src := &flaky{source: source{Reader: bytes.NewReader(file)}}
		r, err := NewReader(src)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Seek(int64(start), io.SeekStart); err != nil {
			t.Fatal(err)
		}
		src.fail = true
		if _, err := r.Read(make([]byte, 1)); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("start %d: broken read = %v", start, err)
		}
		if got, err := io.ReadAll(r); err != nil || !bytes.Equal(got, raw[start:]) {
			t.Errorf("start %d: retry read %d bytes, %v", start, len(got), err)
		}
		_ = r.Close()
	}
}

func TestRejectsDamage(t *testing.T) {
	t.Parallel()
	file := compress(t, sample(2*frameSize))
	edit := func(f func(b []byte) []byte) []byte { return f(bytes.Clone(file)) }
	// The table ends ...[compressed][raw] then the 9-byte footer.
	lastRaw := len(file) - footerSize - 4
	for name, bad := range map[string][]byte{
		"empty":         {},
		"short":         file[len(file)-footerSize+1:],
		"footer only":   file[len(file)-footerSize:],
		"truncated":     file[:len(file)-1],
		"missing start": file[1:],
		"bad magic":     edit(func(b []byte) []byte { b[len(b)-1]++; return b }),
		"checksummed":   edit(func(b []byte) []byte { b[len(b)-5] = 0x80; return b }),
		"huge count":    edit(func(b []byte) []byte { b[len(b)-6] = 0xff; return b }),
		"huge frame": edit(func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[lastRaw:], maxFrameSize+1)
			return b
		}),
	} {
		src := &source{Reader: bytes.NewReader(bad)}
		if _, err := NewReader(src); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: NewReader = %v, want ErrFormat", name, err)
		}
		if !src.closed {
			t.Errorf("%s: source left open", name)
		}
	}

	for name, bad := range map[string][]byte{
		"flipped content": edit(func(b []byte) []byte { b[len(b)/4] ^= 0xff; return b }),
		"wrong raw size":  edit(func(b []byte) []byte { b[lastRaw]++; return b }),
		"largest frame": edit(func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[lastRaw:], maxFrameSize)
			return b
		}),
	} {
		r, _ := open(t, bad)
		if _, err := io.Copy(io.Discard, r); err == nil {
			t.Errorf("%s: read without error", name)
		}
	}
}

// failAfter fails the write that would pass its budget.
type failAfter int

func (f *failAfter) Write(p []byte) (int, error) {
	if *f -= failAfter(len(p)); *f < 0 {
		return 0, io.ErrClosedPipe
	}
	return len(p), nil
}

func TestCompressErrors(t *testing.T) {
	t.Parallel()
	broken := errors.New("broken")
	r := io.MultiReader(bytes.NewReader(sample(frameSize)), iotest.ErrReader(broken))
	if err := Compress(io.Discard, r); !errors.Is(err, broken) {
		t.Errorf("read failure: Compress = %v", err)
	}
	// An endless source must not keep Compress alive once writing fails.
	full := failAfter(0)
	if err := Compress(&full, rand.NewChaCha8([32]byte{})); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("write failure: Compress = %v", err)
	}
	raw := sample(100)
	tableFails := failAfter(len(compress(t, raw)) - 1)
	if err := Compress(&tableFails, bytes.NewReader(raw)); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("seek table write failure: Compress = %v", err)
	}
}
