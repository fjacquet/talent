package config

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadRequiresOrigin(t *testing.T) {
	_, err := Load(env(nil))
	if err == nil || !strings.Contains(err.Error(), "TALENT_ORIGIN") {
		t.Fatalf("err = %v, want mention of TALENT_ORIGIN", err)
	}
}

func TestLoadRejectsOriginWithPath(t *testing.T) {
	if _, err := Load(env(map[string]string{"TALENT_ORIGIN": "https://a.example/x"})); err == nil {
		t.Fatal("want error")
	}
}

func TestLoadReadsSecretFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	if err := os.WriteFile(path, []byte("postgres://u:p@h/db\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(env(map[string]string{
		"TALENT_ORIGIN":            "https://a.example",
		"TALENT_DATABASE_URL_FILE": path,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.DatabaseURL != "postgres://u:p@h/db" {
		t.Fatalf("DatabaseURL = %q", c.DatabaseURL)
	}
}

func TestLoadRejectsUnreadableSecretFile(t *testing.T) {
	_, err := Load(env(map[string]string{
		"TALENT_ORIGIN":           "https://a.example",
		"TALENT_MIGRATE_URL_FILE": filepath.Join(t.TempDir(), "absent"),
	}))
	if err == nil || !strings.Contains(err.Error(), "TALENT_MIGRATE_URL_FILE") {
		t.Fatalf("err = %v, want mention of TALENT_MIGRATE_URL_FILE", err)
	}
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"TALENT_ORIGIN": "https://a.example"}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Addr: ":8080", Origin: "https://a.example", Quotes: true}
	if c != want {
		t.Fatalf("got %+v, want %+v", c, want)
	}
}

func TestLoadRejectsEmptySecretFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	if err := os.WriteFile(path, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(env(map[string]string{
		"TALENT_ORIGIN":                 "https://a.example",
		"TALENT_AUTH_DATABASE_URL_FILE": path,
	}))
	if err == nil || !strings.Contains(err.Error(), "TALENT_AUTH_DATABASE_URL_FILE") {
		t.Fatalf("err = %v, want mention of TALENT_AUTH_DATABASE_URL_FILE", err)
	}
}

func TestLoadRejectsOriginHostAndDefaultPort(t *testing.T) {
	for _, origin := range []string{"https://:8443", "https://a.example:443", "http://a.example:80", "https://[::1]:443", "https://a.example:", "https://[::1]:"} {
		if _, err := Load(env(map[string]string{"TALENT_ORIGIN": origin})); err == nil {
			t.Errorf("%s accepted", origin)
		}
	}
	for _, origin := range []string{"https://a.example:80", "http://a.example:443", "https://a.example:8443", "https://[::1]"} {
		if _, err := Load(env(map[string]string{"TALENT_ORIGIN": origin})); err != nil {
			t.Errorf("%s: %v", origin, err)
		}
	}
}

func TestDemoStaysOnOneMachine(t *testing.T) {
	for origin, allowed := range map[string]bool{
		"http://localhost:8080":         true,
		"http://localhost":              true,
		"https://localhost":             false,
		"https://a.example":             false,
		"http://a.example":              false,
		"http://localhost.a.example":    false,
		"http://localhost@a.example:80": false,
	} {
		c, err := Load(env(map[string]string{"TALENT_ORIGIN": origin, "TALENT_DEMO": "1"}))
		if (err == nil) != allowed || c.Demo != allowed {
			t.Errorf("%s: demo = %v, err = %v, want allowed = %v", origin, c.Demo, err, allowed)
		}
	}
	if _, err := Load(env(map[string]string{"TALENT_ORIGIN": "http://localhost:8080", "TALENT_DEMO": "yes"})); err == nil {
		t.Error("TALENT_DEMO=yes: want an error")
	}
}

// A key alone says nothing of where the names would go: refused rather than guessed.
func TestLoadAI(t *testing.T) {
	all := map[string]string{"TALENT_ORIGIN": "https://a.example", "TALENT_AI_KEY": "k", "TALENT_AI_URL": "https://ai.example/v1", "TALENT_AI_MODEL": "m"}
	if c, err := Load(env(all)); err != nil || c.AIKey != "k" || c.AIURL == "" {
		t.Fatal(c, err)
	}
	for _, missing := range []string{"TALENT_AI_URL", "TALENT_AI_MODEL"} {
		m := maps.Clone(all)
		delete(m, missing)
		if _, err := Load(env(m)); err == nil {
			t.Error("accepted without " + missing)
		}
	}
}

// The key and the names travel in clear over http: only on a machine or a network of one's own.
func TestLoadAIOverHTTP(t *testing.T) {
	for url, accepted := range map[string]bool{
		"http://localhost:11434/v1": true, "http://127.0.0.1/v1": true, "http://[::1]/v1": true, "http://192.168.1.4/v1": true,
		"http://10.0.0.2/v1": true, "http://ollama:11434/v1": true, "https://ai.example/v1": true,
		"http://ai.example/v1": false, "http://8.8.8.8/v1": false, "http://[2001:db8::1]/v1": false,
	} {
		_, err := Load(env(map[string]string{"TALENT_ORIGIN": "https://a.example", "TALENT_AI_KEY": "k", "TALENT_AI_URL": url, "TALENT_AI_MODEL": "m"}))
		if (err == nil) != accepted {
			t.Errorf("%s: %v", url, err)
		}
	}
}

// Automatic quotes are on unless the server says off; the demonstration never asks outside.
func TestQuotesSetting(t *testing.T) {
	for value, want := range map[string]bool{"": true, "on": true, "off": false} {
		c, err := Load(env(map[string]string{"TALENT_ORIGIN": "https://a.example", "TALENT_QUOTES": value}))
		if err != nil || c.Quotes != want {
			t.Errorf("%q: quotes = %v, %v", value, c.Quotes, err)
		}
	}
	if _, err := Load(env(map[string]string{"TALENT_ORIGIN": "https://a.example", "TALENT_QUOTES": "no"})); err == nil {
		t.Error("TALENT_QUOTES=no: want an error")
	}
	c, err := Load(env(map[string]string{"TALENT_ORIGIN": "http://localhost:8080", "TALENT_DEMO": "1"}))
	if err != nil || c.Quotes {
		t.Errorf("demonstration: quotes = %v, %v", c.Quotes, err)
	}
}
