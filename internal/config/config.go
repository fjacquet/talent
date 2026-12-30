// Package config reads the settings from the environment.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	Addr, Origin, DatabaseURL, AuthDatabaseURL, MigrateURL string
	// Operator is shown to whoever is about to register.
	Operator string
	// CategoriesFile lists the categories a new space starts with; empty means those of the program.
	CategoriesFile string
	// MerchantsFile lists the brands and their sites; empty means those of the program.
	MerchantsFile string
	// The AI service that suggests categories, of the OpenAI-compatible form; without a key nothing is sent.
	AIURL, AIModel, AIKey string
	// Demo fills the server with a fictitious family that anybody enters without a key.
	Demo bool
	// Quotes asks Yahoo Finance for the closes of what is held; off in the demonstration.
	Quotes bool
	// MCP serves /mcp, where a personal token reads the books.
	MCP bool
}

func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:           getenv("TALENT_ADDR"),
		Origin:         getenv("TALENT_ORIGIN"),
		Operator:       strings.TrimSpace(getenv("TALENT_OPERATOR")),
		CategoriesFile: getenv("TALENT_CATEGORIES_FILE"),
		MerchantsFile:  getenv("TALENT_MERCHANTS_FILE"),
		AIURL:          getenv("TALENT_AI_URL"),
		AIModel:        getenv("TALENT_AI_MODEL"),
	}
	if c.Addr == "" {
		c.Addr = ":8080"
	}

	switch v := getenv("TALENT_DEMO"); v {
	case "", "0", "1":
		c.Demo = v == "1"
	default:
		return Config{}, errors.New("TALENT_DEMO must be 1 or 0")
	}

	switch v := getenv("TALENT_QUOTES"); v {
	case "", "on", "off":
		c.Quotes = v != "off" && !c.Demo
	default:
		return Config{}, errors.New("TALENT_QUOTES must be on or off")
	}

	switch v := getenv("TALENT_MCP"); v {
	case "", "on", "off":
		c.MCP = v == "on"
	default:
		return Config{}, errors.New("TALENT_MCP must be on or off")
	}

	u, err := url.Parse(c.Origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || c.Origin != u.Scheme+"://"+u.Host {
		return Config{}, errors.New("TALENT_ORIGIN must be set to scheme://host[:port], with no path")
	}

	// Browsers leave the default port out of the Origin header, so writing it would never match.
	if u.Scheme == "https" && u.Port() == "443" || u.Scheme == "http" && u.Port() == "80" {
		return Config{}, errors.New("TALENT_ORIGIN must not write out the default port of its scheme")
	}

	// Without this, one setting copied to a real server would open a door there.
	if c.Demo && (u.Scheme != "http" || u.Hostname() != "localhost") {
		return Config{}, errors.New("TALENT_DEMO is only for a server on one's own machine: TALENT_ORIGIN must be http://localhost[:port]")
	}

	for _, secret := range []struct {
		name string
		dst  *string
	}{
		{"TALENT_DATABASE_URL", &c.DatabaseURL},
		{"TALENT_AUTH_DATABASE_URL", &c.AuthDatabaseURL},
		{"TALENT_MIGRATE_URL", &c.MigrateURL},
		{"TALENT_AI_KEY", &c.AIKey},
	} {
		*secret.dst = getenv(secret.name)
		if path := getenv(secret.name + "_FILE"); path != "" {
			b, err := os.ReadFile(path)
			if err != nil {
				return Config{}, fmt.Errorf("%s_FILE: %w", secret.name, err)
			}
			*secret.dst = strings.TrimRight(string(b), "\r\n")
			if *secret.dst == "" {
				return Config{}, fmt.Errorf("%s_FILE: the file is empty", secret.name)
			}
		}
	}
	if c.AIKey != "" {
		if u, err := url.Parse(c.AIURL); err != nil || u.Scheme != "https" && (u.Scheme != "http" || !near(u.Hostname())) || u.Host == "" || c.AIModel == "" {
			return Config{}, errors.New("with TALENT_AI_KEY_FILE, TALENT_AI_URL and TALENT_AI_MODEL must be set; http is only for this machine or a private network")
		}
	}
	return c, nil
}

// near reports a host of one's own: a loopback or private address, or a name without a dot, such as
// localhost or a service of a Docker network.
func near(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return !strings.Contains(host, ".")
}
