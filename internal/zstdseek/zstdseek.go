// Package zstdseek reads and writes the zstd seekable format: content cut
// into independent frames, followed by a table of their sizes in a
// skippable frame. Any zstd decoder reads the whole file ("zstd -d" works
// unchanged), and a reader that knows the table can start at any offset by
// decoding a single frame.
//
// Format: https://github.com/facebook/zstd/blob/dev/contrib/seekable_format/zstd_seekable_compression_format.md
package zstdseek

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sort"

	"github.com/klauspost/compress/zstd"
	"golang.org/x/sync/errgroup"
)

const (
	// frameSize is the uncompressed size of every frame but the last. A
	// ranged read decodes at most one frame it does not need.
	frameSize = 1 << 20
	// maxFrameSize bounds the memory a foreign file can make us allocate.
	maxFrameSize = 128 << 20

	skippableMagic = 0x184D2A5E
	seekableMagic  = 0x8F92EAB1
	headerSize     = 8 // skippable frame magic + length
	entrySize      = 8 // compressed size + decompressed size
	footerSize     = 9 // frame count + descriptor + seekable magic

	// none marks a source position or frame index that is not known.
	none = -1
)

// ErrFormat means the content does not end in a usable seek table.
var ErrFormat = errors.New("zstdseek: not a seekable zstd file")

// Compress writes r to w in the seekable format, compressing frames on
// every available core.
func Compress(w io.Writer, r io.Reader) error {
	workers := runtime.GOMAXPROCS(0)
	enc, err := zstd.NewWriter(nil,
		zstd.WithEncoderConcurrency(workers),
		// Weights hardly ever repeat, so nearly all the saving is entropy
		// coding, which the encoder skips by default when it finds no
		// matches.
		zstd.WithAllLitEntropyCompression(true),
	)
	if err != nil {
		return fmt.Errorf("zstdseek: %w", err)
	}
	defer func() { _ = enc.Close() }()

	// Frames are compressed concurrently and written in order: the reader
	// queues one result channel per frame, and the queue's capacity bounds
	// how many frames are in memory.
	type frame struct {
		compressed []byte
		rawSize    int
	}
	queue := make(chan chan frame, workers)
	stop := make(chan struct{})
	var table []byte
	var g errgroup.Group
	g.Go(func() error {
		defer close(stop)
		for result := range queue {
			f := <-result
			if _, err := w.Write(f.compressed); err != nil {
				return fmt.Errorf("zstdseek: writing frame: %w", err)
			}
			table = binary.LittleEndian.AppendUint32(table, uint32(len(f.compressed)))
			table = binary.LittleEndian.AppendUint32(table, uint32(f.rawSize))
		}
		return nil
	})
	readErr := func() error {
		defer close(queue)
		for {
			raw := make([]byte, frameSize)
			n, err := io.ReadFull(r, raw)
			if n > 0 {
				result := make(chan frame, 1)
				select {
				case queue <- result:
				case <-stop:
					return nil // The writer failed; its error is reported below.
				}
				go func() { result <- frame{enc.EncodeAll(raw[:n], nil), n} }()
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}()
	if err := errors.Join(readErr, g.Wait()); err != nil {
		return err
	}

	out := binary.LittleEndian.AppendUint32(nil, skippableMagic)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(table)+footerSize))
	out = append(out, table...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(table)/entrySize))
	out = append(out, 0) // descriptor: no per-frame checksums in the table
	out = binary.LittleEndian.AppendUint32(out, seekableMagic)
	if _, err := w.Write(out); err != nil {
		return fmt.Errorf("zstdseek: writing seek table: %w", err)
	}
	return nil
}

// Reader serves the uncompressed content of a seekable file. It is not
// safe for concurrent use.
type Reader struct {
	src io.ReadSeekCloser
	dec *zstd.Decoder
	// rawEnds and srcEnds hold each frame's end offset, uncompressed and
	// compressed.
	rawEnds, srcEnds []int64
	pos              int64
	srcPos           int64
	frame            []byte
	frameIndex       int
}

// NewReader reads src's seek table. The Reader owns src: closing it closes
// src, and src is closed when NewReader fails.
func NewReader(src io.ReadSeekCloser) (*Reader, error) {
	r, err := newReader(src)
	if err != nil {
		_ = src.Close()
		return nil, err
	}
	return r, nil
}

func newReader(src io.ReadSeekCloser) (*Reader, error) {
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("zstdseek: %w", err)
	}
	if size < headerSize+footerSize {
		return nil, ErrFormat
	}
	footer := make([]byte, footerSize)
	if err := readAt(src, footer, size-footerSize); err != nil {
		return nil, err
	}
	// Checksummed tables (descriptor != 0) have larger entries; Compress
	// never writes them.
	if binary.LittleEndian.Uint32(footer[5:]) != seekableMagic || footer[4] != 0 {
		return nil, ErrFormat
	}
	tableSize := int64(binary.LittleEndian.Uint32(footer)) * entrySize
	tableStart := size - footerSize - tableSize
	if tableStart < headerSize {
		return nil, ErrFormat
	}
	table := make([]byte, tableSize)
	if err := readAt(src, table, tableStart); err != nil {
		return nil, err
	}

	r := &Reader{src: src, srcPos: none, frameIndex: none}
	var rawEnd, srcEnd int64
	for len(table) > 0 {
		rawSize := binary.LittleEndian.Uint32(table[4:])
		if rawSize > maxFrameSize {
			return nil, ErrFormat
		}
		srcEnd += int64(binary.LittleEndian.Uint32(table))
		rawEnd += int64(rawSize)
		r.srcEnds = append(r.srcEnds, srcEnd)
		r.rawEnds = append(r.rawEnds, rawEnd)
		table = table[entrySize:]
	}
	if srcEnd != tableStart-headerSize {
		return nil, ErrFormat
	}
	r.dec, err = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxFrameSize))
	if err != nil {
		return nil, fmt.Errorf("zstdseek: %w", err)
	}
	return r, nil
}

func readAt(src io.ReadSeeker, p []byte, offset int64) error {
	if _, err := src.Seek(offset, io.SeekStart); err != nil {
		return fmt.Errorf("zstdseek: %w", err)
	}
	if _, err := io.ReadFull(src, p); err != nil {
		return fmt.Errorf("zstdseek: reading seek table: %w", err)
	}
	return nil
}

// Size returns the uncompressed size.
func (r *Reader) Size() int64 {
	if len(r.rawEnds) == 0 {
		return 0
	}
	return r.rawEnds[len(r.rawEnds)-1]
}

// Read implements io.Reader.
func (r *Reader) Read(p []byte) (int, error) {
	if r.pos >= r.Size() {
		return 0, io.EOF
	}
	// The first frame ending after pos contains it.
	i := sort.Search(len(r.rawEnds), func(i int) bool { return r.rawEnds[i] > r.pos })
	if i != r.frameIndex {
		if err := r.load(i); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.frame[int64(len(r.frame))-(r.rawEnds[i]-r.pos):])
	r.pos += int64(n)
	return n, nil
}

// load decodes frame i. Frames read in order come from one continuous read
// of src, so a remote src serves a whole file with a single request.
func (r *Reader) load(i int) error {
	var rawStart, srcStart int64
	if i > 0 {
		rawStart, srcStart = r.rawEnds[i-1], r.srcEnds[i-1]
	}
	if r.srcPos != srcStart {
		if _, err := r.src.Seek(srcStart, io.SeekStart); err != nil {
			return fmt.Errorf("zstdseek: %w", err)
		}
	}
	r.srcPos, r.frameIndex = none, none
	compressed := make([]byte, r.srcEnds[i]-srcStart)
	if _, err := io.ReadFull(r.src, compressed); err != nil {
		return fmt.Errorf("zstdseek: reading frame %d: %w", i, err)
	}
	frame, err := r.dec.DecodeAll(compressed, r.frame[:0])
	if err != nil {
		return fmt.Errorf("zstdseek: decoding frame %d: %w", i, err)
	}
	if int64(len(frame)) != r.rawEnds[i]-rawStart {
		return fmt.Errorf("zstdseek: frame %d has the wrong size: %w", i, ErrFormat)
	}
	r.frame, r.frameIndex, r.srcPos = frame, i, r.srcEnds[i]
	return nil
}

// Seek implements io.Seeker. Nothing is read until the next Read.
func (r *Reader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += r.pos
	case io.SeekEnd:
		offset += r.Size()
	default:
		return 0, fmt.Errorf("zstdseek: invalid seek whence %d", whence)
	}
	if offset < 0 {
		return 0, fmt.Errorf("zstdseek: negative seek position %d", offset)
	}
	r.pos = offset
	return offset, nil
}

// Close releases the decoder and closes the source.
func (r *Reader) Close() error {
	r.dec.Close()
	return r.src.Close()
}
