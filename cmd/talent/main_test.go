package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fjacquet/talent/internal/config"
)

func server(t *testing.T, status int) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			status = http.StatusNotFound
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(s.Close)
	return s.Listener.Addr().String()
}

func TestHealthcheck(t *testing.T) {
	if err := healthcheck(server(t, http.StatusOK)); err != nil {
		t.Errorf("200: %v", err)
	}
	if err := healthcheck(server(t, http.StatusServiceUnavailable)); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("503: err = %v", err)
	}
	_, port, err := net.SplitHostPort(server(t, http.StatusOK))
	if err != nil {
		t.Fatal(err)
	}
	if err := healthcheck(":" + port); err != nil {
		t.Errorf(":port: %v", err)
	}
}

func TestCommandsRequireDatabaseURLs(t *testing.T) {
	t.Setenv("TALENT_ORIGIN", "https://a.example")
	// An unusable address makes serve return instead of blocking if a check is missing.
	t.Setenv("TALENT_ADDR", "invalid")
	for _, c := range []struct{ command, set, want string }{
		{"migrate", "", "TALENT_MIGRATE_URL"},
		{"serve", "", "TALENT_DATABASE_URL"},
		{"serve", "TALENT_DATABASE_URL", "TALENT_AUTH_DATABASE_URL"},
	} {
		// Nothing inherited from the shell may reach a real database.
		for _, name := range []string{"TALENT_DATABASE_URL", "TALENT_AUTH_DATABASE_URL", "TALENT_MIGRATE_URL"} {
			t.Setenv(name, "")
			t.Setenv(name+"_FILE", "")
		}
		if c.set != "" {
			t.Setenv(c.set, "postgres://u@127.0.0.1:1/db")
		}
		if err := run([]string{c.command}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want mention of %s", c.command, err, c.want)
		}
	}
}

// The demonstration is fictitious and open to all: nothing of it goes to a service that is paid for.
func TestDemonstrationAsksNoAIService(t *testing.T) {
	cfg := config.Config{AIURL: "https://ai.example/v1", AIModel: "m", AIKey: "k"}
	if suggester(cfg) == nil {
		t.Error("a key sets the service")
	}
	cfg.Demo = true
	if suggester(cfg) != nil {
		t.Error("asked from the demonstration")
	}
}
