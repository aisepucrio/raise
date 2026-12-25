package app

import (
	"testing"
	"time"
)

func TestConfigValidateAdmin(t *testing.T) {
	for _, c := range []struct {
		username, password string
		ok                 bool
	}{
		{"", "", true},
		{"admin", "a-long-password", true},
		{"admin", "", false},
		{"", "a-long-password", false},
	} {
		err := Config{AdminUsername: c.username, AdminPassword: c.password}.validate()
		if (err == nil) != c.ok {
			t.Errorf("username %q, password %q: got %v, want ok=%v", c.username, c.password, err, c.ok)
		}
	}
}

func TestConfigDBMaxConns(t *testing.T) {
	cfg := Config{GitConcurrency: 4, GitHubConcurrency: 20, GitLabConcurrency: 10, JiraConcurrency: 10, StackOverflowConcurrency: 5}
	// All queues: 5 (default) + 4 + 20 + 10 + 10 + 5 = 54 workers -> 54 + 16 = 70.
	if got := cfg.WorkerDBMaxConns(nil); got != 70 {
		t.Errorf("WorkerDBMaxConns(all) = %d, want 70", got)
	}
	// Single small queue floors at 32.
	if got := cfg.WorkerDBMaxConns([]string{"stackoverflow"}); got != 32 {
		t.Errorf("WorkerDBMaxConns(so) = %d, want 32", got)
	}
	// Explicit override wins.
	cfg.DBMaxConns = 48
	if got := cfg.WorkerDBMaxConns(nil); got != 48 || cfg.APIDBMaxConns() != 48 {
		t.Errorf("override DBMaxConns = worker:%d api:%d, want 48", got, cfg.APIDBMaxConns())
	}
	if err := (Config{DBMaxConns: -1}).validate(); err == nil {
		t.Error("expected error for negative DBMaxConns")
	}
}

func TestNewHTTPTransport(t *testing.T) {
	tr := newHTTPTransport()
	if tr.MaxIdleConns != 256 || tr.MaxIdleConnsPerHost != 64 || tr.IdleConnTimeout != 90*time.Second {
		t.Errorf("transport = %+v", tr)
	}
}
