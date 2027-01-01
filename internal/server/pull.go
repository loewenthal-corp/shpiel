package server

import (
	"bytes"
	"cmp"
	_ "embed"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/loewenthal-corp/shpiel/internal/backend"
)

// pullScript is the fixed part of the download script.
//
//go:embed pull.sh
var pullScript string

// pullLookups bounds concurrent storage lookups while building a script.
const pullLookups = 32

// handlePull serves GET /api/models/{id}/pull/{rev}: a POSIX shell script
// that downloads the repo with curl, zstd, and sha256sum, so a machine gets
// a model at full speed with nothing installed. Files the backend can serve
// directly are fetched from storage; the rest come through Shpiel.
func (s *Server) handlePull(w http.ResponseWriter, r *http.Request) {
	route := routeFrom(r)
	token := bearerToken(r)
	m, err := s.relay.ResolveManifest(r.Context(), route.RepoKind, route.Repo, revision(route), token)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	files := make([]*backend.FileEntry, 0, len(m.Files))
	for i := range m.Files {
		// The path ends up in a shell script on someone else's machine.
		if !safeScriptPath(m.Files[i].Path) {
			s.writeError(w, r, fmt.Errorf("pull: %s has an unsafe file path %q", route.Repo, m.Files[i].Path))
			return
		}
		// Sequential: filling in a missing digest rewrites the manifest.
		entry, err := s.relay.EnsureEntry(r.Context(), route.RepoKind, route.Repo, m, m.Files[i].Path, token)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		files = append(files, entry)
	}
	// Biggest first, so that no large file starts when the rest are done.
	slices.SortStableFunc(files, func(a, b *backend.FileEntry) int { return cmp.Compare(b.Size, a.Size) })

	direct := make([]*backend.DirectDownload, len(files))
	g, ctx := errgroup.WithContext(r.Context())
	g.SetLimit(pullLookups)
	for i, f := range files {
		g.Go(func() error {
			var err error
			direct[i], err = s.relay.DirectDownload(ctx, route.RepoKind, route.Repo, f)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		s.writeError(w, r, err)
		return
	}

	scheme, host := requestSchemeHost(r)
	resolve := (&url.URL{Scheme: scheme, Host: host}).String() + "/" + route.Repo.String() + "/resolve/" + m.CommitSHA + "/"

	tools := "curl sha1sum sha256sum tee tr xargs"
	if slices.ContainsFunc(direct, func(d *backend.DirectDownload) bool { return d != nil && d.Compressed }) {
		tools += " zstd"
	}
	var list strings.Builder
	for i, f := range files {
		source, from := "shpiel", resolve+(&url.URL{Path: f.Path}).EscapedPath()
		if d := direct[i]; d != nil {
			source, from = "raw", d.URL
			if d.Compressed {
				source = "zstd"
			}
		}
		fmt.Fprintf(&list, "%s\n%s\n%d\n%s\n%s\n", source, from, f.Size, f.Digest.Hex(), f.Path)
	}

	var script bytes.Buffer
	fmt.Fprintf(&script, `#!/bin/sh
# Downloads %[1]s at commit %[2]s.
# Usage: curl -fsSL <this URL> | sh -s -- [directory]
# The links below can expire, and work for anyone who has them.
repo=%[1]s
default_dir=./%[3]s
tools='%[4]s'
files() {
	cat <<'SHPIEL_FILES'
%[5]sSHPIEL_FILES
}
`, route.Repo, m.CommitSHA, route.Repo.Name, tools, list.String())
	script.WriteString(pullScript)

	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(script.Bytes())
}

// safeScriptPath accepts relative paths that stay inside the download
// directory and cannot break out of their line in the script.
func safeScriptPath(p string) bool {
	return fs.ValidPath(p) && p != "." && !strings.ContainsFunc(p, func(c rune) bool {
		return c < ' ' || c == 0x7f
	})
}
