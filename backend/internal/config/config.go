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
	PreviewCUDA, CUDAWarmup                               bool
	PreviewWorkers                                        int
	CacheMax, CacheReserve                                int64
	Trusted                                               []netip.Prefix
	RequireAll, RequireAdmins                             bool
	Hardware                                              string
	Vault                                                 *crypto.Vault
	DSN, Search, SearchKey, Origin, Admin, Password, Addr string
	Secure                                                bool
}

func Load() (Config, error) {
	c := Config{SearchKey: os.Getenv("MEILI_API_KEY"), DSN: os.Getenv("DATABASE_URL"), Search: strings.TrimRight(os.Getenv("MEILI_URL"), "/"), Origin: os.Getenv("PUBLIC_ORIGIN"), Admin: os.Getenv("ADMIN_USER"), Password: os.Getenv("ADMIN_PASSWORD"), Addr: os.Getenv("LISTEN_ADDR")}
	for name, option := range map[string]struct {
		value      *int64
		defaultMiB int64
	}{
		"CACHE_MAX_MIB":      {&c.CacheMax, 51200},
		"CACHE_MIN_FREE_MIB": {&c.CacheReserve, 2048},
	} {
		n := option.defaultMiB
		if raw := os.Getenv(name); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 40)
			if err != nil || v <= 0 {
				return c, errors.New("invalid " + name)
			}
			n = v
		}
		*option.value = n << 20
	}
	switch os.Getenv("TRICKPLAY_HWACCEL") {
	case "", "cpu":
	case "cuda":
		c.PreviewCUDA = true
	default:
		return c, errors.New("invalid TRICKPLAY_HWACCEL")
	}
	c.PreviewWorkers = 1
	if raw := os.Getenv("TRICKPLAY_WORKERS"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 4 {
			return c, errors.New("invalid TRICKPLAY_WORKERS")
		}
		c.PreviewWorkers = n
	}
	c.Hardware = os.Getenv("TRANSCODER_HWACCEL")
	switch c.Hardware {
	case "":
		c.Hardware = "cpu"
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
	for name, target := range map[string]*bool{"CUDA_WARMUP": &c.CUDAWarmup, "REQUIRE_2FA_ALL": &c.RequireAll, "REQUIRE_2FA_FOR_ADMINS": &c.RequireAdmins} {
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
