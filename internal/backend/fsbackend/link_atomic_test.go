package fsbackend

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/loewenthal-corp/shpiel/internal/backend"
	"github.com/loewenthal-corp/shpiel/internal/fakehub"
	"github.com/loewenthal-corp/shpiel/internal/hfapi"
)

// Concurrent manifest backfills and blob writes can materialize the same
// snapshot path. Neither may truncate the content-addressed source blob.
func TestConcurrentLinkSnapshotFileKeepsBlobIntact(t *testing.T) {
	b := newTestBackend(t)
	ctx := context.Background()
	repo, _ := hfapi.ParseRepoID("fixtures/e2e-model")
	content := bytes.Repeat([]byte("x"), 131072)
	digest := backend.SHA256Digest(fakehub.SHA256Hex(content))
	if err := b.PutBlob(ctx, hfapi.RepoKindModel, repo, digest, bytes.NewReader(content), int64(len(content))); err != nil {
		t.Fatal(err)
	}

	const iterations = 20
	const workers = 8
	const rounds = 25
	for i := range iterations {
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				for range rounds {
					if err := b.linkSnapshotFile(hfapi.RepoKindModel, repo, commitA, "vae/decoder.bin", digest); err != nil {
						errs <- err
						return
					}
				}
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("iteration %d: link snapshot: %v", i, err)
		}

		blobPath, err := b.blobPath(hfapi.RepoKindModel, repo, digest)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(blobPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, content) {
			t.Fatalf("iteration %d: blob = %d bytes, want %d", i, len(got), len(content))
		}
		snapshot := filepath.Join(b.Root(), "models--fixtures--e2e-model", "snapshots", commitA, "vae", "decoder.bin")
		got, err = os.ReadFile(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, content) {
			t.Fatalf("iteration %d: snapshot content = %d bytes, want %d", i, len(got), len(content))
		}
		entries, err := os.ReadDir(filepath.Dir(snapshot))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != "decoder.bin" {
			t.Fatalf("iteration %d: snapshot directory contains temporary files: %v", i, entries)
		}
	}
}

// The copy fallback must never follow a snapshot symlink back to its source.
func TestCopyFileDoesNotFollowSymlink(t *testing.T) {
	rootDir := t.TempDir()
	src := filepath.Join(rootDir, "blob")
	dst := filepath.Join(rootDir, "snapshot")
	content := bytes.Repeat([]byte("y"), 131072)
	if err := os.WriteFile(src, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src, dst); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := copyFile(root, "blob", "snapshot"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("copyFile destination error = %v, want os.ErrExist", err)
	}
	got, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("source = %d bytes, want %d", len(got), len(content))
	}
}

func TestRelativePathRejectsEscape(t *testing.T) {
	b := newTestBackend(t)
	if _, err := b.relativePath(filepath.Join(b.Root(), "..", "escape")); err == nil {
		t.Fatal("relativePath accepted a path outside the backend root")
	}
}

// A previous interrupted copy can leave a truncated blob behind. A later
// upload of the same digest must repair it instead of treating it as valid.
func TestPutBlobRebuildsTruncatedBlob(t *testing.T) {
	b := newTestBackend(t)
	ctx := context.Background()
	repo, _ := hfapi.ParseRepoID("org/truncated")
	content := bytes.Repeat([]byte("z"), 131072)
	digest := backend.SHA256Digest(fakehub.SHA256Hex(content))
	if err := b.PutBlob(ctx, hfapi.RepoKindModel, repo, digest, bytes.NewReader(content), int64(len(content))); err != nil {
		t.Fatal(err)
	}
	target, err := b.blobPath(hfapi.RepoKindModel, repo, digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(target, 0); err != nil {
		t.Fatal(err)
	}
	if err := b.PutBlob(ctx, hfapi.RepoKindModel, repo, digest, bytes.NewReader(content), int64(len(content))); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("repaired blob = %d bytes, want %d", len(got), len(content))
	}
}

func TestPutBlobAcceptsEmptyBlob(t *testing.T) {
	b := newTestBackend(t)
	ctx := context.Background()
	repo, _ := hfapi.ParseRepoID("org/empty")
	var content []byte
	digest := backend.SHA256Digest(fakehub.SHA256Hex(content))
	for i := range 2 {
		if err := b.PutBlob(ctx, hfapi.RepoKindModel, repo, digest, bytes.NewReader(content), 0); err != nil {
			t.Fatalf("put %d: %v", i, err)
		}
	}
	// A declared empty object must also replace stale non-empty bytes.
	target, err := b.blobPath(hfapi.RepoKindModel, repo, digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.PutBlob(ctx, hfapi.RepoKindModel, repo, digest, bytes.NewReader(content), 0); err != nil {
		t.Fatal(err)
	}
	info, err := b.StatBlob(ctx, hfapi.RepoKindModel, repo, digest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size != 0 {
		t.Fatalf("empty blob size = %d, want 0", info.Size)
	}
}
