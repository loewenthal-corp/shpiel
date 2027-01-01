package s3backend

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/loewenthal-corp/shpiel/internal/backend"
	"github.com/loewenthal-corp/shpiel/internal/hfapi"
)

func put(t *testing.T, b *Backend, content []byte, size int64) (backend.Digest, error) {
	t.Helper()
	repo, _ := hfapi.ParseRepoID("org/repo")
	digest := backend.SHA256Digest(sha256Hex(content))
	return digest, b.PutBlob(context.Background(), hfapi.RepoKindModel, repo, digest, bytes.NewReader(content), size)
}

// TestCompressedBlobs covers every mix of setting and stored form: blobs
// are written the way the setting says and read back whatever it says.
func TestCompressedBlobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, _ := hfapi.ParseRepoID("org/repo")
	large := bytes.Repeat([]byte("weights "), minCompressSize/8)
	for _, tc := range []struct {
		name       string
		compress   bool
		content    []byte
		size       int64
		compressed bool
	}{
		{"large", true, large, int64(len(large)), true},
		{"large, unknown size", true, large, -1, true},
		{"just too small", true, large[1:], int64(len(large) - 1), false},
		{"compression off", false, large, int64(len(large)), false},
	} {
		b, fake := newTestBackend(t, "")
		b.compress, b.directDownloads = tc.compress, true
		digest, err := put(t, b, tc.content, tc.size)
		if err != nil {
			t.Fatalf("%s: PutBlob: %v", tc.name, err)
		}
		for _, setting := range []bool{true, false} {
			b.compress = setting
			// Putting it again must not add the other form.
			if _, err := put(t, b, tc.content, tc.size); err != nil {
				t.Errorf("%s: second PutBlob: %v", tc.name, err)
			}
			info, err := b.StatBlob(ctx, hfapi.RepoKindModel, repo, digest)
			if err != nil || info.Size != int64(len(tc.content)) {
				t.Errorf("%s: StatBlob = %+v, %v", tc.name, info, err)
			}
			rc, err := b.OpenBlob(ctx, hfapi.RepoKindModel, repo, digest)
			if err != nil {
				t.Fatalf("%s: OpenBlob: %v", tc.name, err)
			}
			got, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil || !bytes.Equal(got, tc.content) {
				t.Errorf("%s: read %d bytes, %v", tc.name, len(got), err)
			}
			d, err := b.DirectDownload(ctx, hfapi.RepoKindModel, repo, digest)
			if err != nil || d.Compressed != tc.compressed || !strings.Contains(d.URL, "X-Amz-Expires=21600&") {
				t.Errorf("%s: DirectDownload = %+v, %v", tc.name, d, err)
			}
		}
		keys := fake.Keys()
		if len(keys) != 1 || strings.HasSuffix(keys[0], ".zst") != tc.compressed {
			t.Errorf("%s: stored as %v", tc.name, keys)
		}
	}
}

func TestCompressedBlobRejectsBadContent(t *testing.T) {
	// No t.Parallel: the spool directory comes from the environment.
	t.Setenv("TMPDIR", t.TempDir())
	ctx := context.Background()
	repo, _ := hfapi.ParseRepoID("org/repo")
	b, fake := newTestBackend(t, "")
	b.compress, b.directDownloads = true, true
	large := make([]byte, minCompressSize)

	wrong := backend.SHA256Digest(strings.Repeat("1", 64))
	err := b.PutBlob(ctx, hfapi.RepoKindModel, repo, wrong, bytes.NewReader(large), int64(len(large)))
	if !errors.Is(err, backend.ErrDigestMismatch) {
		t.Errorf("wrong digest: PutBlob = %v", err)
	}
	for _, size := range []int64{0, int64(len(large) + 1)} {
		if _, err := put(t, b, large, size); err == nil {
			t.Errorf("wrong size %d accepted", size)
		}
	}
	broken := errors.New("connection lost")
	err = b.PutBlob(ctx, hfapi.RepoKindModel, repo, wrong, io.MultiReader(bytes.NewReader(large), errReader{broken}), -1)
	if !errors.Is(err, broken) {
		t.Errorf("broken upload: PutBlob = %v", err)
	}
	if keys := fake.Keys(); len(keys) != 0 {
		t.Errorf("rejected content reached the bucket: %v", keys)
	}
	if left, err := os.ReadDir(os.Getenv("TMPDIR")); err != nil || len(left) != 0 {
		t.Errorf("spool files left behind: %v, %v", left, err)
	}

	// An object that is not a seekable zstd file fails to open.
	digest := backend.SHA256Digest(sha256Hex(large))
	fake.Seed(b.blobKey(hfapi.RepoKindModel, repo, digest)+".zst", large)
	if _, err := b.StatBlob(ctx, hfapi.RepoKindModel, repo, digest); err == nil {
		t.Error("StatBlob accepted a damaged object")
	}
	if _, err := b.OpenBlob(ctx, hfapi.RepoKindModel, repo, digest); err == nil {
		t.Error("OpenBlob accepted a damaged object")
	}
	if _, err := b.DirectDownload(ctx, hfapi.RepoKindModel, repo, wrong); !errors.Is(err, backend.ErrBlobNotFound) {
		t.Errorf("DirectDownload of a missing blob = %v", err)
	}
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }
