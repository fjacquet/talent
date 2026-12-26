// Package config reads the settings from the environment.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	Addr, Origin, DatabaseURL, AuthDatabaseURL, MigrateURL string
	// Operator and Country are shown to whoever is about to register.
	Operator, Country string
	Trial             bool
}

func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:     getenv("TALENT_ADDR"),
		Origin:   getenv("TALENT_ORIGIN"),
		Trial:    getenv("TALENT_TRIAL") == "1",
		Operator: strings.TrimSpace(getenv("TALENT_OPERATOR")),
		Country:  strings.TrimSpace(getenv("TALENT_COUNTRY")),
	}
	if c.Addr == "" {
		c.Addr = ":8080"
	}

	u, err := url.Parse(c.Origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || c.Origin != u.Scheme+"://"+u.Host {
		return Config{}, errors.New("TALENT_ORIGIN must be set to scheme://host[:port], with no path")
	}

	// Browsers leave the default port out of the Origin header, so writing it would never match.
	if u.Scheme == "https" && u.Port() == "443" || u.Scheme == "http" && u.Port() == "80" {
		return Config{}, errors.New("TALENT_ORIGIN must not write out the default port of its scheme")
	}

	for name, dst := range map[string]*string{
		"TALENT_DATABASE_URL":      &c.DatabaseURL,
		"TALENT_AUTH_DATABASE_URL": &c.AuthDatabaseURL,
		"TALENT_MIGRATE_URL":       &c.MigrateURL,
	} {
		*dst = getenv(name)
		if path := getenv(name + "_FILE"); path != "" {
			b, err := os.ReadFile(path)
			if err != nil {
				return Config{}, fmt.Errorf("%s_FILE: %w", name, err)
			}
			*dst = strings.TrimRight(string(b), "\r\n")
			if *dst == "" {
				return Config{}, fmt.Errorf("%s_FILE: the file is empty", name)
			}
		}
	}
	return c, nil
}
