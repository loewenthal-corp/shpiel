package s3client_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/loewenthal-corp/shpiel/internal/fakes3"
	"github.com/loewenthal-corp/shpiel/internal/s3client"
)

// newUploader returns a client with 10-byte parts on a strict fake bucket.
// intercept sees every request first and may answer it.
func newUploader(t *testing.T, intercept func(w http.ResponseWriter, r *http.Request) bool) (*s3client.Client, *fakes3.Server) {
	t.Helper()
	fake := fakes3.New("bkt", "AKID", "secret")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !intercept(w, r) {
			fake.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := s3client.New(s3client.Options{
		Endpoint: srv.URL, Bucket: "bkt",
		Credentials: s3client.Credentials{AccessKeyID: "AKID", SecretAccessKey: "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	c.SetPartSize(10)
	return c, fake
}

func putFile(c *s3client.Client, content []byte) error {
	sum := sha256.Sum256(content)
	return c.PutFile(context.Background(), "k", bytes.NewReader(content), int64(len(content)), hex.EncodeToString(sum[:]))
}

func TestPutFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ size, parts int }{
		{1, 0}, {10, 0}, {11, 2}, {20, 2}, {95, 10},
		// S3 allows 10,000 parts, so these need 11-byte ones.
		{100_001, 9091}, {110_000, 10_000},
	} {
		var parts atomic.Int32
		c, fake := newUploader(t, func(_ http.ResponseWriter, r *http.Request) bool {
			if r.URL.Query().Has("partNumber") {
				parts.Add(1)
			}
			return false
		})
		content := make([]byte, tc.size)
		for i := range content {
			content[i] = byte(i % 251)
		}
		if err := putFile(c, content); err != nil {
			t.Fatalf("size %d: %v", tc.size, err)
		}
		if got, _ := fake.Object("k"); !bytes.Equal(got, content) {
			t.Errorf("size %d: stored %d bytes that differ", tc.size, len(got))
		}
		if int(parts.Load()) != tc.parts {
			t.Errorf("size %d: %d parts, want %d", tc.size, parts.Load(), tc.parts)
		}
	}
}

// A failed upload must report the failure, store nothing, and leave no
// parts behind to be billed for.
func TestPutFileFailures(t *testing.T) {
	t.Parallel()
	s3Error := func(w http.ResponseWriter, status int) {
		w.WriteHeader(status)
		fmt.Fprint(w, "<Error><Code>InternalError</Code><Message>try later</Message></Error>")
	}
	for name, tc := range map[string]struct {
		intercept func(w http.ResponseWriter, r *http.Request) bool
		open      int // uploads the client could not clean up
	}{
		"create": {func(w http.ResponseWriter, r *http.Request) bool {
			if !r.URL.Query().Has("uploads") {
				return false
			}
			s3Error(w, 500)
			return true
		}, 0},
		"no upload id": {func(w http.ResponseWriter, r *http.Request) bool {
			if !r.URL.Query().Has("uploads") {
				return false
			}
			fmt.Fprint(w, "<InitiateMultipartUploadResult/>")
			return true
		}, 0},
		"part": {func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Query().Get("partNumber") != "2" {
				return false
			}
			_, _ = io.Copy(io.Discard, r.Body)
			s3Error(w, 500)
			return true
		}, 0},
		"complete answers 200 with an error": {func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPost || !r.URL.Query().Has("uploadId") {
				return false
			}
			s3Error(w, 200)
			return true
		}, 0},
		"abort too": {func(w http.ResponseWriter, r *http.Request) bool {
			if !r.URL.Query().Has("uploadId") || r.Method == http.MethodPut {
				return false
			}
			s3Error(w, 503)
			return true
		}, 1},
	} {
		c, fake := newUploader(t, tc.intercept)
		err := putFile(c, make([]byte, 35))
		if err == nil {
			t.Errorf("%s: PutFile succeeded", name)
			continue
		}
		if name != "no upload id" && !strings.Contains(err.Error(), "InternalError") {
			t.Errorf("%s: error hides the cause: %v", name, err)
		}
		if name == "abort too" && strings.Count(err.Error(), "InternalError") != 2 {
			t.Errorf("%s: want both failures reported, got %v", name, err)
		}
		if _, ok := fake.Object("k"); ok {
			t.Errorf("%s: object stored", name)
		}
		if fake.OpenUploads() != tc.open {
			t.Errorf("%s: %d uploads left open, want %d", name, fake.OpenUploads(), tc.open)
		}
	}
}
