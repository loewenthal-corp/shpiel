package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/loewenthal-corp/shpiel/internal/backend"
	"github.com/loewenthal-corp/shpiel/internal/config"
	"github.com/loewenthal-corp/shpiel/internal/fakehub"
	"github.com/loewenthal-corp/shpiel/internal/fakes3"
	"github.com/loewenthal-corp/shpiel/internal/hfapi"
)

const (
	pullCommit = "cccccccccccccccccccccccccccccccccccccccc"
	pullPath   = "/api/models/org/model/pull/main"
)

// pullFiles is a repo with one file big enough to be stored compressed.
func pullFiles() map[string][]byte {
	rng := rand.New(rand.NewPCG(3, 4)) // #nosec G404 -- test data
	weights := make([]byte, 3<<20+5)
	for i := range weights {
		weights[i] = byte(rng.IntN(16))
	}
	return map[string][]byte{
		"model.safetensors":     weights,
		"config.json":           []byte(`{"a": 1}`),
		"sub dir/it's $(odd).b": []byte("odd name"),
		"empty":                 {},
	}
}

// startBucket serves a Shpiel whose store is a compressing bucket already
// holding pullFiles.
func startBucket(t *testing.T, direct bool) (url string, bucket *fakes3.Server, files map[string][]byte) {
	t.Helper()
	bucket = fakes3.New("models", "AKIDPULL", "pull-secret")
	bucketSrv := httptest.NewServer(bucket)
	t.Cleanup(bucketSrv.Close)
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDPULL")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "pull-secret")
	t.Setenv("AWS_SESSION_TOKEN", "")

	url, bk := startApp(t, config.BackendConfig{
		Type: "s3", Bucket: "models", Endpoint: bucketSrv.URL,
		Compression: "zstd", DirectDownloads: direct,
	}, "")
	files = pullFiles()
	repo, _ := hfapi.ParseRepoID("org/model")
	m := &backend.Manifest{Repo: repo, Kind: hfapi.RepoKindModel, CommitSHA: pullCommit, FetchedAt: time.Now()}
	for path, content := range files {
		sum := sha256.Sum256(content)
		digest := backend.SHA256Digest(hex.EncodeToString(sum[:]))
		m.Files = append(m.Files, backend.FileEntry{Path: path, Size: int64(len(content)), Digest: digest})
		if err := bk.PutBlob(context.Background(), m.Kind, repo, digest, bytes.NewReader(content), int64(len(content))); err != nil {
			t.Fatal(err)
		}
	}
	if err := bk.PutManifest(context.Background(), m, map[string]string{"main": pullCommit}); err != nil {
		t.Fatal(err)
	}
	return url, bucket, files
}

func startApp(t *testing.T, bc config.BackendConfig, upstream string) (string, backend.Backend) {
	t.Helper()
	cfg := config.Default()
	cfg.Log.Level = "error"
	cfg.Backends = map[string]config.BackendConfig{"store": bc}
	cfg.Routes = []config.Route{{Match: "*", Primary: "store"}}
	if upstream != "" {
		cfg.Upstream.HuggingFace.PullThrough = true
		cfg.Upstream.HuggingFace.Endpoint = upstream
	}
	a, err := Build(cfg)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	srv := httptest.NewServer(a.Server.Handler())
	t.Cleanup(srv.Close)
	return srv.URL, a.Relay.Backends()[0]
}

func get(t *testing.T, url, byteRange string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, body
}

// runScript pipes a pull script into sh the way the docs say to.
func runScript(t *testing.T, script []byte, dest string, env ...string) (string, error) {
	t.Helper()
	for _, tool := range []string{"curl", "sha1sum", "sha256sum", "sh", "xargs", "zstd"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	cmd := exec.Command("sh", "-s", "--", dest) // #nosec G204 -- a test directory
	cmd.Stdin = bytes.NewReader(script)
	cmd.Env = append(append(os.Environ(), "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1"), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func checkFiles(t *testing.T, dest string, files map[string][]byte) {
	t.Helper()
	for path, want := range files {
		got, err := os.ReadFile(filepath.Join(dest, path))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: got %d bytes, %v, want %d", path, len(got), err, len(want))
		}
	}
	err := filepath.WalkDir(dest, func(path string, _ os.DirEntry, err error) error {
		if strings.HasSuffix(path, ".shpiel-part") {
			t.Errorf("leftover partial file %s", path)
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

func TestPullScriptFromBucket(t *testing.T) {
	url, bucket, files := startBucket(t, true)
	status, header, script := get(t, url+pullPath, "")
	if status != http.StatusOK || header.Get("Cache-Control") != "no-store" {
		t.Fatalf("pull script: status %d, headers %v", status, header)
	}
	if strings.Contains(string(script), url) {
		t.Error("script sends downloads through Shpiel, want the bucket for every file")
	}
	if first := strings.Index(string(script), "\nzstd\n"); first < 0 || first > strings.Index(string(script), "\nraw\n") {
		t.Error("the compressed weights should be listed first")
	}

	dest := filepath.Join(t.TempDir(), "a model")
	out, err := runScript(t, script, dest)
	if err != nil || strings.Count(out, "done ") != len(files) {
		t.Fatalf("script: %v\n%s", err, out)
	}
	checkFiles(t, dest, files)

	// Again with one file damaged at its old size: only that one is fetched.
	if err := os.WriteFile(filepath.Join(dest, "config.json"), []byte(`{"a": 2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = runScript(t, script, dest)
	if err != nil || strings.Count(out, "have ") != len(files)-1 || !strings.Contains(out, "done config.json") {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	checkFiles(t, dest, files)

	// A script cut off in transit must do nothing at all.
	for _, cut := range []int{len(script) / 4, len(script) / 2, len(script) - len("main \"$@\"\n")} {
		untouched := filepath.Join(t.TempDir(), "cut")
		_, _ = runScript(t, script[:cut], untouched)
		if _, err := os.Stat(untouched); err == nil {
			t.Errorf("script cut at byte %d still ran", cut)
		}
	}

	// Wrong content in the bucket never becomes a model file.
	for _, key := range bucket.Keys() {
		if strings.HasSuffix(key, ".zst") {
			enc, err := zstd.NewWriter(nil)
			if err != nil {
				t.Fatal(err)
			}
			bucket.Seed(key, enc.EncodeAll(make([]byte, len(files["model.safetensors"])), nil))
		}
	}
	dest = t.TempDir()
	out, err = runScript(t, script, dest)
	if err == nil || !strings.Contains(out, "could not download model.safetensors") {
		t.Errorf("damaged bucket: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dest, "model.safetensors")); err == nil {
		t.Error("damaged weights were put in place")
	}
}

// Without direct downloads every file comes through Shpiel, uncompressed.
func TestPullScriptThroughShpiel(t *testing.T) {
	url, _, files := startBucket(t, false)
	_, _, script := get(t, url+pullPath, "")
	if strings.Contains(string(script), "X-Amz-Signature") || strings.Contains(string(script), " zstd'") {
		t.Error("script uses the bucket or zstd with direct downloads off")
	}
	dest := t.TempDir()
	if out, err := runScript(t, script, dest); err != nil {
		t.Fatalf("script: %v\n%s", err, out)
	}
	checkFiles(t, dest, files)
}

// Hugging Face clients see compressed blobs as the plain files they are.
func TestResolveCompressedBlob(t *testing.T) {
	url, _, files := startBucket(t, true)
	want := files["model.safetensors"]
	file := url + "/org/model/resolve/main/model.safetensors"
	if status, _, got := get(t, file, ""); status != http.StatusOK || !bytes.Equal(got, want) {
		t.Errorf("whole file: status %d, %d bytes", status, len(got))
	}
	if status, _, got := get(t, file, "bytes=1048570-2097160"); status != http.StatusPartialContent || !bytes.Equal(got, want[1048570:2097161]) {
		t.Errorf("range: status %d, %d bytes", status, len(got))
	}
}

// A model Shpiel has never seen is pulled through while the script runs;
// small files are then checked against their git hash, and the caller's
// token is passed on.
func TestPullScriptUncachedModel(t *testing.T) {
	hub := fakehub.New()
	var mu sync.Mutex
	var tokens []string
	hubSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/resolve/") {
			mu.Lock()
			tokens = append(tokens, r.Header.Get("Authorization"))
			mu.Unlock()
		}
		hub.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(hubSrv.Close)
	files := pullFiles()
	delete(files, "empty")
	hub.AddModel("org/model", files, "model.safetensors")
	url, _ := startApp(t, config.BackendConfig{Type: "fs", Path: t.TempDir()}, hubSrv.URL)

	_, _, script := get(t, url+pullPath, "")
	dest := t.TempDir()
	if out, err := runScript(t, script, dest, "HF_TOKEN=hf_test", "SHPIEL_JOBS=1"); err != nil {
		t.Fatalf("script: %v\n%s", err, out)
	}
	checkFiles(t, dest, files)
	mu.Lock()
	defer mu.Unlock()
	if len(tokens) != len(files) || tokens[0] != "Bearer hf_test" {
		t.Errorf("upstream saw tokens %q", tokens)
	}
}

func TestPullScriptRejectsUnsafePaths(t *testing.T) {
	url, bk := startApp(t, config.BackendConfig{Type: "fs", Path: t.TempDir()}, "")
	repo, _ := hfapi.ParseRepoID("org/model")
	m := &backend.Manifest{
		Repo: repo, Kind: hfapi.RepoKindModel, CommitSHA: pullCommit,
		Files: []backend.FileEntry{{Path: "a\nSHPIEL_FILES\n}\necho owned", Digest: backend.SHA256Digest(strings.Repeat("a", 64))}},
	}
	if err := bk.PutManifest(context.Background(), m, map[string]string{"main": pullCommit}); err != nil {
		t.Fatal(err)
	}
	if status, _, body := get(t, url+pullPath, ""); status != http.StatusInternalServerError || strings.Contains(string(body), "owned") {
		t.Errorf("status %d, body %q", status, body)
	}
	if status, _, _ := get(t, strings.Replace(url+pullPath, "main", "nope", 1), ""); status != http.StatusNotFound {
		t.Errorf("unknown revision: status %d", status)
	}
}
