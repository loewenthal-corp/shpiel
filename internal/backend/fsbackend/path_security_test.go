package fsbackend

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loewenthal-corp/shpiel/internal/backend"
	"github.com/loewenthal-corp/shpiel/internal/hfapi"
)

func newPathSecurityBackend(t *testing.T) (*Backend, hfapi.RepoID, string) {
	t.Helper()
	base := t.TempDir()
	b, err := New("path-security", filepath.Join(base, "store"))
	if err != nil {
		t.Fatal(err)
	}
	repo, err := hfapi.ParseRepoID("org/repo")
	if err != nil {
		t.Fatal(err)
	}
	return b, repo, base
}

func TestOpenBlobRejectsTraversalDigest(t *testing.T) {
	b, repo, base := newPathSecurityBackend(t)
	secret := filepath.Join(base, "secret")
	if err := os.WriteFile(secret, []byte("outside the store"), 0o600); err != nil {
		t.Fatal(err)
	}
	blobDir := filepath.Join(b.Root(), "models--org--repo", "blobs")
	rel, err := filepath.Rel(blobDir, secret)
	if err != nil {
		t.Fatal(err)
	}

	rc, err := b.OpenBlob(context.Background(), hfapi.RepoKindModel, repo, backend.NewDigest("sha256", rel))
	if err == nil {
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		t.Fatalf("OpenBlob read outside the store through digest %q: %q", rel, data)
	}
}

func TestPutManifestRejectsTraversalDigest(t *testing.T) {
	b, repo, _ := newPathSecurityBackend(t)
	m := &backend.Manifest{
		Repo:      repo,
		Kind:      hfapi.RepoKindModel,
		CommitSHA: strings.Repeat("1", 40),
		Files: []backend.FileEntry{{
			Path:   "weights.bin",
			Digest: backend.NewDigest("sha256", "../../../secret"),
		}},
	}
	if err := b.PutManifest(context.Background(), m, nil); err == nil {
		t.Fatal("PutManifest accepted a digest that escapes the blob directory")
	}
}

func TestGetManifestRejectsTraversalCommitSHA(t *testing.T) {
	b, repo, base := newPathSecurityBackend(t)
	outside := filepath.Join(base, "outside.json")
	if err := os.WriteFile(outside, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestDir := filepath.Join(b.Root(), ".shpiel", "models--org--repo", "manifests")
	rel, err := filepath.Rel(manifestDir, strings.TrimSuffix(outside, ".json"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := b.GetManifest(context.Background(), hfapi.RepoKindModel, repo, rel); err == nil {
		t.Fatalf("GetManifest read outside the store through commit SHA %q", rel)
	}
}

func TestCreateRepoRejectsInvalidCoordinates(t *testing.T) {
	tests := []struct {
		name string
		kind hfapi.RepoKind
		repo hfapi.RepoID
	}{
		{name: "traversal kind", kind: hfapi.RepoKind("../outside"), repo: hfapi.RepoID{Owner: "org", Name: "repo"}},
		{name: "traversal repo", kind: hfapi.RepoKindModel, repo: hfapi.RepoID{Owner: "org", Name: "../repo"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, _, _ := newPathSecurityBackend(t)
			if err := b.CreateRepo(context.Background(), tc.kind, tc.repo); err == nil {
				t.Fatalf("CreateRepo accepted kind %q and repo %q", tc.kind, tc.repo.String())
			}
		})
	}
}

func TestPutManifestStoresMetadataInsideRoot(t *testing.T) {
	b, repo, _ := newPathSecurityBackend(t)
	commitSHA := strings.Repeat("1", 40)
	m := &backend.Manifest{
		Repo:      repo,
		Kind:      hfapi.RepoKindModel,
		CommitSHA: commitSHA,
		Files:     []backend.FileEntry{{Path: "config.json"}},
	}
	if err := b.PutManifest(context.Background(), m, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(b.Root(), ".shpiel", "models--org--repo", "manifests", commitSHA+".json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("manifest metadata is not at its contained path %q: %v", path, err)
	}
}

func TestCreateRepoSupportsModelsAndDatasets(t *testing.T) {
	b, repo, _ := newPathSecurityBackend(t)
	for _, kind := range []hfapi.RepoKind{hfapi.RepoKindModel, hfapi.RepoKindDataset} {
		if err := b.CreateRepo(context.Background(), kind, repo); err != nil {
			t.Errorf("CreateRepo(%q): %v", kind, err)
		}
		dir := filepath.Join(b.Root(), kind.APIPrefix()+"--org--repo")
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("CreateRepo(%q) did not create %q: %v", kind, dir, err)
		}
	}
}
