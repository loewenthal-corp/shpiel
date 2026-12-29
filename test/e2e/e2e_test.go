//go:build e2e

// Package e2e proves the M0 exit criterion with real components: the actual
// shpiel binary (built from source, started via its CLI with a config
// file), a hermetic in-process fakehub as upstream, and an unmodified
// huggingface_hub / hf CLI client running in Docker with only HF_ENDPOINT
// pointed at Shpiel.
//
// Run via: task e2e   (requires Docker; skipped otherwise unless
// SHPIEL_E2E_REQUIRE=1)
package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/loewenthal-corp/shpiel/internal/fakehub"
)

const clientImage = "shpiel-e2e-hf-client"

var (
	sharedShpielDir   string
	buildShpielOnce   sync.Once
	buildShpielPath   string
	buildShpielOutput []byte
	buildShpielErr    error
	clientImageOnce   sync.Once
	clientImageOutput []byte
	clientImageErr    error
)

func TestMain(m *testing.M) {
	var err error
	sharedShpielDir, err = os.MkdirTemp("", "shpiel-e2e-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create shared e2e directory: %v\n", err)
		os.Exit(1)
	}
	code := m.Run()
	if err := os.RemoveAll(sharedShpielDir); err != nil {
		fmt.Fprintf(os.Stderr, "remove shared e2e directory: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func TestRealHFClientAgainstShpiel(t *testing.T) {
	t.Parallel()
	requireDocker(t)
	repoRoot := repoRoot(t)

	// --- Fixture ---
	files := map[string][]byte{
		"config.json":       []byte(`{"model_type":"e2e","hidden_size":32}`),
		"tokenizer.json":    []byte(`{"version":"1.0"}`),
		"model.safetensors": deterministicBytes(2 << 20), // 2 MiB, LFS
		"vae/decoder.bin":   deterministicBytes(128 << 10),
	}
	hub := fakehub.New()
	commit := hub.AddModel("fixtures/e2e-model", files)
	hubSrv := httptest.NewServer(hub.Handler())
	defer hubSrv.Close()

	// --- Build and start the real shpiel binary ---
	sh := startShpiel(t, repoRoot, fmt.Sprintf(`upstream:
  huggingface:
    endpoint: %s
    pull_through: true
    refresh_interval: 1m
`, hubSrv.URL))
	apiPort, metricsPort := sh.apiPort, sh.metricsPort

	// --- Run the real HF client in Docker ---
	buildClientImage(t, repoRoot)

	expected := map[string]map[string]any{}
	for path, content := range files {
		sum := sha256.Sum256(content)
		expected[path] = map[string]any{"sha256": hex.EncodeToString(sum[:]), "size": len(content)}
	}
	expectedJSON, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}

	out := runClient(t, repoRoot, []string{
		"-e", fmt.Sprintf("HF_ENDPOINT=http://host.docker.internal:%d", apiPort),
		"-e", "E2E_REPO=fixtures/e2e-model",
		"-e", "E2E_COMMIT=" + commit,
		"-e", "E2E_FILES=" + string(expectedJSON),
		"-e", "HF_HUB_DISABLE_TELEMETRY=1",
	}, "/client/verify.py")

	if !strings.Contains(out, "E2E_OK") {
		t.Fatalf("client verification did not reach E2E_OK:\n%s", out)
	}

	// --- Observability: the pull-through actually happened and was counted ---
	metrics := httpGetBody(t, fmt.Sprintf("http://127.0.0.1:%d/metrics", metricsPort))
	for _, want := range []string{
		`shpiel_pullthrough_fetches_total{kind="blob",outcome="ok"}`,
		`shpiel_pullthrough_fetches_total{kind="manifest",outcome="ok"}`,
		`shpiel_http_requests_total`,
	} {
		if !strings.Contains(metrics, want) {
			t.Errorf("metrics missing %s", want)
		}
	}

	// --- Second client run: everything served from cache, no new upstream blob fetches ---
	blobFetchesBefore := hub.Requests("GET", "/cdn/") + hub.Requests("GET", "/fixtures/e2e-model/resolve")
	out = runClient(t, repoRoot, []string{
		"-e", fmt.Sprintf("HF_ENDPOINT=http://host.docker.internal:%d", apiPort),
		"-e", "E2E_REPO=fixtures/e2e-model",
		"-e", "E2E_COMMIT=" + commit,
		"-e", "E2E_FILES=" + string(expectedJSON),
		"-e", "HF_HUB_DISABLE_TELEMETRY=1",
	}, "/client/verify.py")
	if !strings.Contains(out, "E2E_OK") {
		t.Fatalf("second client run failed:\n%s", out)
	}
	blobFetchesAfter := hub.Requests("GET", "/cdn/") + hub.Requests("GET", "/fixtures/e2e-model/resolve")
	if blobFetchesAfter != blobFetchesBefore {
		t.Errorf("second run hit upstream for blobs (%d -> %d fetches); cache is not serving", blobFetchesBefore, blobFetchesAfter)
	}
}

// TestRealHFClientUploadToShpiel proves the M1 write-path exit shape:
// unmodified huggingface_hub create_repo / upload_folder / delete_file and
// the hf CLI push a model into Shpiel, and every byte reads back.
func TestRealHFClientUploadToShpiel(t *testing.T) {
	t.Parallel()
	requireDocker(t)
	repoRoot := repoRoot(t)

	// No upstream: the write path stands alone (air-gapped shape).
	sh := startShpiel(t, repoRoot, "")
	buildClientImage(t, repoRoot)

	out := runClient(t, repoRoot, []string{
		"-e", fmt.Sprintf("HF_ENDPOINT=http://host.docker.internal:%d", sh.apiPort),
		"-e", "E2E_REPO=fixtures/uploaded-model",
		"-e", "HF_HUB_DISABLE_TELEMETRY=1",
		// huggingface_hub >= 1.x uploads through Xet by default (hf_xet is
		// bundled) with no LFS fallback; until Shpiel implements Xet write
		// (spec M4), hub-1.x researchers must set this. Downloads need no
		// such flag — the read path degrades cleanly.
		"-e", "HF_HUB_DISABLE_XET=1",
	}, "/client/upload.py")
	if !strings.Contains(out, "E2E_UPLOAD_OK") {
		t.Fatalf("upload verification did not reach E2E_UPLOAD_OK:\n%s", out)
	}

	// Observability: commits were counted.
	metrics := httpGetBody(t, fmt.Sprintf("http://127.0.0.1:%d/metrics", sh.metricsPort))
	if !strings.Contains(metrics, `shpiel_commits_total{outcome="ok"}`) {
		t.Error("metrics missing shpiel_commits_total")
	}
}

// --- helpers ---

// shpielProc is a running shpiel binary under test.
type shpielProc struct {
	apiPort     int
	metricsPort int
}

// startShpiel builds the real binary and serves it with an FS backend in a
// temp dir. extraConfig is appended YAML (e.g. an upstream block).
func startShpiel(t *testing.T, repoRoot, extraConfig string) *shpielProc {
	t.Helper()
	return startShpielWithConfig(t, repoRoot, func(apiPort, metricsPort int) string {
		return fmt.Sprintf(`---
listen:
  api: "0.0.0.0:%d"
  metrics: "127.0.0.1:%d"
backends:
  cache:
    type: fs
    path: %s
routes:
  - match: "*"
    primary: cache
log:
  level: debug
  format: text
%s`, apiPort, metricsPort, t.TempDir(), extraConfig)
	})
}

// startShpielWithConfig builds the binary and serves it with a caller-built
// config (ports are allocated first and handed to the builder).
func startShpielWithConfig(t *testing.T, repoRoot string, buildCfg func(apiPort, metricsPort int) string) *shpielProc {
	t.Helper()
	bin := buildShpiel(t, repoRoot)
	apiPort, metricsPort := freePort(t), freePort(t)
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, cfgPath, buildCfg(apiPort, metricsPort))

	shpiel := exec.Command(bin, "serve", "--config", cfgPath)
	shpiel.Stdout = testWriter{t, "shpiel"}
	shpiel.Stderr = testWriter{t, "shpiel"}
	if err := shpiel.Start(); err != nil {
		t.Fatalf("starting shpiel: %v", err)
	}
	t.Cleanup(func() {
		_ = shpiel.Process.Kill()
		_ = shpiel.Wait()
	})
	waitReady(t, fmt.Sprintf("http://127.0.0.1:%d/readyz", apiPort))
	return &shpielProc{apiPort: apiPort, metricsPort: metricsPort}
}

func requireDocker(t *testing.T) {
	t.Helper()
	if err := exec.Command("docker", "version").Run(); err != nil {
		if os.Getenv("SHPIEL_E2E_REQUIRE") == "1" {
			t.Fatalf("docker is required (SHPIEL_E2E_REQUIRE=1) but unavailable: %v", err)
		}
		t.Skipf("docker unavailable, skipping e2e: %v", err)
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

func buildShpiel(t *testing.T, repoRoot string) string {
	t.Helper()
	buildShpielOnce.Do(func() {
		buildShpielPath = filepath.Join(sharedShpielDir, "shpiel")
		cmd := exec.Command("go", "build", "-o", buildShpielPath, "./cmd/shpiel")
		cmd.Dir = repoRoot
		buildShpielOutput, buildShpielErr = cmd.CombinedOutput()
	})
	if buildShpielErr != nil {
		t.Fatalf("building shpiel: %v\n%s", buildShpielErr, buildShpielOutput)
	}
	return buildShpielPath
}

func buildClientImage(t *testing.T, repoRoot string) {
	t.Helper()
	// Parallel tests share one image tag, so only one Docker build may write it.
	clientImageOnce.Do(func() {
		cmd := exec.Command("docker", "build",
			"-t", clientImage,
			"-f", filepath.Join(repoRoot, "containers", "hf-client.Dockerfile"),
			filepath.Join(repoRoot, "containers"))
		clientImageOutput, clientImageErr = cmd.CombinedOutput()
	})
	if clientImageErr != nil {
		t.Fatalf("building client image: %v\n%s", clientImageErr, clientImageOutput)
	}
}

func runClient(t *testing.T, repoRoot string, env []string, script string) string {
	t.Helper()
	args := []string{"run", "--rm",
		"--add-host=host.docker.internal:host-gateway",
		"-v", filepath.Join(repoRoot, "test", "e2e", "client") + ":/client:ro",
	}
	args = append(args, env...)
	args = append(args, clientImage, script)
	cmd := exec.Command("docker", args...)
	out, err := cmd.CombinedOutput()
	t.Logf("client output:\n%s", out)
	if err != nil {
		t.Fatalf("client run failed: %v", err)
	}
	return string(out)
}

var (
	freePortMu     sync.Mutex
	allocatedPorts = map[int]struct{}{}
)

func freePort(t *testing.T) int {
	t.Helper()
	for {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()

		// Reserve each port for the package lifetime so parallel tests cannot
		// receive the same recently released port.
		freePortMu.Lock()
		_, exists := allocatedPorts[port]
		if !exists {
			allocatedPorts[port] = struct{}{}
		}
		freePortMu.Unlock()
		if !exists {
			return port
		}
	}
}

func waitReady(t *testing.T, url string) {
	t.Helper()
	client := newIsolatedHTTPClient()
	defer client.CloseIdleConnections()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("shpiel never became ready at %s", url)
}

func newIsolatedHTTPClient() *http.Client {
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
}

func httpGetBody(t *testing.T, url string) string {
	t.Helper()
	client := newIsolatedHTTPClient()
	defer client.CloseIdleConnections()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type testWriter struct {
	t    *testing.T
	name string
}

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Logf("[%s] %s", w.name, strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// deterministicBytes generates n stable pseudo-random bytes (xorshift32).
func deterministicBytes(n int) []byte {
	buf := make([]byte, n)
	state := uint32(0xe2e)
	for i := range buf {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		buf[i] = byte(state)
	}
	return buf
}
