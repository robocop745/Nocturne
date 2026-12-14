package config

import (
	"errors"
	"net/netip"
	"net/url"
	"nocturne/internal/crypto"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Trusted                                               []netip.Prefix
	RequireAll, RequireAdmins                             bool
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
	proxies, ok := os.LookupEnv("TRUSTED_PROXIES")
	if !ok {
		proxies = "127.0.0.1/32,::1/128"
	}
	if proxies != "" {
		for _, part := range strings.Split(proxies, ",") {
			p, e := netip.ParsePrefix(strings.TrimSpace(part))
			if e != nil {
				return c, errors.New("invalid TRUSTED_PROXIES CIDR")
			}
			c.Trusted = append(c.Trusted, p.Masked())
		}
	}
	for name, target := range map[string]*bool{"REQUIRE_2FA_ALL": &c.RequireAll, "REQUIRE_2FA_FOR_ADMINS": &c.RequireAdmins} {
		if v := os.Getenv(name); v != "" {
			b, e := strconv.ParseBool(v)
			if e != nil {
				return c, errors.New("invalid " + name)
			}
			*target = b
		}
	}
	if (c.RequireAll || c.RequireAdmins) && c.Vault == nil {
		return c, errors.New("2FA requires ENCRYPTION_KEY")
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
