package autoupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"go.uber.org/zap"
)

const oldBinary, newBinary = "old binary", "new binary"

// release serves one release whose asset has the given digest, and returns a
// client that updates the file at the returned path.
func release(t *testing.T, digest string) (*Client, string) {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asset" {
			_, _ = w.Write([]byte(newBinary))
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","assets":[{"name":"adm-` + runtime.GOOS + `-` + runtime.GOARCH +
			`","browser_download_url":"` + server.URL + `/asset","digest":"` + digest + `"}]}`))
	}))
	t.Cleanup(server.Close)
	path := filepath.Join(t.TempDir(), "adm")
	if err := os.WriteFile(path, []byte(oldBinary), 0o700); err != nil {
		t.Fatal(err)
	}
	c := NewClient("owner", "repo", zap.NewNop())
	c.apiURL = server.URL
	c.executable = func() (string, error) { return path, nil }
	return c, path
}

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestAnUnverifiedUpdateIsRefused(t *testing.T) {
	for name, digest := range map[string]string{
		"no checksum":    "",
		"wrong checksum": digestOf("something else"),
		"other kind":     "md5:0123456789abcdef0123456789abcdef",
		"not a digest":   "sha256:zz",
	} {
		c, path := release(t, digest)
		if err := c.CheckAndUpdate(); err == nil {
			t.Errorf("%s: update accepted", name)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != oldBinary {
			t.Errorf("%s: binary is %q, %v", name, got, err)
		}
	}
}

func TestAVerifiedUpdateIsInstalled(t *testing.T) {
	c, path := release(t, digestOf(newBinary))
	if err := c.CheckAndUpdate(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != newBinary {
		t.Errorf("binary is %q, %v", got, err)
	}
}

func TestAutomaticUpdateIsOffUnlessTurnedOn(t *testing.T) {
	for value, want := range map[string]bool{"": false, "false": false, "0": false, "yes please": false, "true": true, "1": true} {
		t.Setenv("ADM_AUTO_UPDATE", value)
		if got := NewClient("owner", "repo", zap.NewNop()).enabled; got != want {
			t.Errorf("ADM_AUTO_UPDATE=%q: enabled=%v", value, got)
		}
	}
}
