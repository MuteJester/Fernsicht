package harness

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// NtfyStub records what fernsicht publishes.
type NtfyStub struct {
	*httptest.Server
	Mu   sync.Mutex
	Reqs []NtfyReq
}

type NtfyReq struct{ Title, Tags, Body string }

func NewNtfy(t *testing.T) *NtfyStub {
	s := &NtfyStub{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		s.Mu.Lock()
		s.Reqs = append(s.Reqs, NtfyReq{r.Header.Get("Title"), r.Header.Get("Tags"), string(b[:n])})
		s.Mu.Unlock()
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *NtfyStub) Got() []NtfyReq {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return append([]NtfyReq(nil), s.Reqs...)
}

// NotifyConfig writes a config whose [notify] table holds body, and
// returns its path.
func NotifyConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte("[notify]\n"+body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func NtfyConfig(t *testing.T, s *NtfyStub, extra string) string {
	return NotifyConfig(t, `ntfy_url = "`+s.URL+`/topic"`+"\n"+extra)
}
