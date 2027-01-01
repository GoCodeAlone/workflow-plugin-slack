package internal

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Public dependency resolution is intentionally separate from the small
// release and registry operations that require their own credentials.
func TestPublicDependencyCredentialBoundary(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Dir(filepath.Dir(file))
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ci := read(".github/workflows/ci.yml")
	release := read(".github/workflows/release.yml")
	for _, tc := range []struct {
		name      string
		body      string
		checkouts int
	}{
		{"ci", ci, 2},
		{"release", release, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, line := range strings.Split(tc.body, "\n") {
				switch strings.TrimSpace(line) {
				case "GOPRIVATE: ''", "GONOPROXY: 'none'", "GONOSUMDB: 'none'":
					continue
				}
				for _, bad := range []string{"goprivate", "gonoproxy", "gonosumdb", "gonosumcheck", "insteadof", "github.com/gocodealone/*", "persist-credentials: true"} {
					if strings.Contains(strings.ToLower(line), bad) {
						t.Errorf("public Go workflow contains forbidden credential transport %q", bad)
					}
				}
			}
			for _, key := range []string{"GOPRIVATE: ''", "GONOPROXY: 'none'", "GONOSUMDB: 'none'"} {
				if strings.Count(tc.body, key) != 1 {
					t.Errorf("public Go workflow must declare exactly one %q", key)
				}
			}
			for _, want := range []string{
				"GOENV: 'off'", "GOWORK: 'off'", "GOAUTH: 'off'",
				"GOPROXY: https://proxy.golang.org", "GOSUMDB: sum.golang.org",
				"GOPRIVATE: ''", "GONOPROXY: 'none'", "GONOSUMDB: 'none'", "GOVCS: '*:off'",
				"go mod download", "go list -m -mod=readonly all", "go mod verify",
				"git diff --exit-code -- go.mod go.sum",
			} {
				if !strings.Contains(tc.body, want) {
					t.Errorf("public Go workflow missing %q", want)
				}
			}
			if strings.Count(tc.body, "persist-credentials: false") != tc.checkouts ||
				strings.Count(tc.body, "cache: false") != tc.checkouts {
				t.Fatal("all dependency build checkouts/caches must be explicitly fresh and non-persisted")
			}
		})
	}
	t.Run("ordinary-build-and-contract", func(t *testing.T) {
		for _, want := range []string{
			"go build -mod=readonly ./...", "go test -mod=readonly ./... -v -race -count=1",
			"go build -mod=readonly -o \"$RUNNER_TEMP/slack-ci\" ./cmd/workflow-plugin-slack",
			"go run github.com/GoCodeAlone/workflow/cmd/wfctl@v0.20.1 plugin validate --file plugin.json --strict-contracts",
		} {
			if !strings.Contains(ci, want) {
				t.Errorf("ordinary compile/test/contract command missing %q", want)
			}
		}
		if strings.Contains(ci, "RELEASES_TOKEN") {
			t.Fatal("ordinary CI may not receive release credentials")
		}
	})
	t.Run("scoped-release-operations", func(t *testing.T) {
		const publish = "github-token: ${{ secrets.RELEASES_TOKEN || github.token }}"
		if strings.Count(release, "RELEASES_TOKEN") != 1 || strings.Count(release, publish) != 1 {
			t.Fatal("release token must remain scoped to existing publication step only")
		}
		for _, want := range []string{
			"fetch-depth: 0", "GOFLAGS: -mod=readonly", "WFCTL_VERSION: v0.78.0",
			"gh release download", "GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}",
			"goreleaser/goreleaser-action@5daf1e915a5f0af01ddbcd89a43b8061ff4f1a89",
			"GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}",
			"wfctl plugin validate-contract --for-publish", "\"${{ runner.temp }}/wfctl-bin/wfctl\" plugin verify-capabilities --binary \"$BIN\" .",
			"token: ${{ secrets.repo_dispatch_token }}", "event-type: plugin-release",
		} {
			if !strings.Contains(release, want) {
				t.Errorf("existing release owner operation missing %q", want)
			}
		}
	})
	t.Run("goreleaser-inherits-public-policy", func(t *testing.T) {
		body := read(".goreleaser.yaml")
		for _, bad := range []string{"GOPRIVATE", "GONOSUM", "GONOPROXY", "GOPROXY", "GOAUTH", "GOVCS", "insteadOf"} {
			if strings.Contains(body, bad) {
				t.Errorf("GoReleaser overrides public Go resolution with %q", bad)
			}
		}
		if !strings.Contains(body, "CGO_ENABLED=0") {
			t.Fatal("existing native build mode missing")
		}
	})
}
