package config

import (
	"errors"
	"net/url"
	"nocturne/internal/crypto"
	"os"
	"strings"
)

type Config struct {
	Hardware                                              string
	Vault                                                 *crypto.Vault
	DSN, Search, SearchKey, Origin, Admin, Password, Addr string
	Secure                                                bool
}

func Load() (Config, error) {
	c := Config{SearchKey: os.Getenv("MEILI_API_KEY"), DSN: os.Getenv("DATABASE_URL"), Search: strings.TrimRight(os.Getenv("MEILI_URL"), "/"), Origin: os.Getenv("PUBLIC_ORIGIN"), Admin: os.Getenv("ADMIN_USER"), Password: os.Getenv("ADMIN_PASSWORD"), Addr: os.Getenv("LISTEN_ADDR")}
	c.Hardware = os.Getenv("TRANSCODER_HWACCEL")
	switch c.Hardware {
	case "":
		c.Hardware = "auto"
	case "cpu", "nvenc", "auto":
	default:
		return c, errors.New("invalid TRANSCODER_HWACCEL")
	}
	if key := os.Getenv("ENCRYPTION_KEY"); key != "" {
		var err error
		c.Vault, err = crypto.New(key)
		if err != nil {
			return c, err
		}
	}
	if c.Addr == "" {
		c.Addr = ":8080"
	}
	if c.Admin == "" {
		c.Admin = "admin"
	}
	if c.DSN == "" {
		return c, errors.New("DATABASE_URL required")
	}
	for _, v := range []string{c.Search, c.Origin} {
		u, e := url.Parse(v)
		if e != nil || u.Hostname() == "" || u.User != nil || u.Scheme+"://"+u.Host != v || (u.Scheme != "http" && u.Scheme != "https") {
			return c, errors.New("MEILI_URL and PUBLIC_ORIGIN must be HTTP(S) origins")
		}
	}
	c.Secure = strings.HasPrefix(c.Origin, "https://")
	if !c.Secure && os.Getenv("ALLOW_HTTP") != "true" {
		return c, errors.New("use HTTPS or explicitly set ALLOW_HTTP=true for development")
	}
	return c, nil
}
