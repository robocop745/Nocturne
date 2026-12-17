package config

import "testing"

func TestHardware(t *testing.T) {
	for k, v := range map[string]string{"DATABASE_URL": "postgres://localhost", "PUBLIC_ORIGIN": "https://localhost", "MEILI_URL": "http://localhost:7700", "ENCRYPTION_KEY": "", "REQUIRE_2FA_ALL": "", "REQUIRE_2FA_FOR_ADMINS": "", "TRUSTED_PROXIES": ""} {
		t.Setenv(k, v)
	}
	for _, mode := range []string{"", "cpu", "auto", "nvenc"} {
		t.Setenv("TRANSCODER_HWACCEL", mode)
		c, e := Load()
		if mode == "" {
			mode = "cpu"
		}
		if e != nil || c.Hardware != mode {
			t.Fatal(e, c.Hardware)
		}
	}
	for _, mode := range []string{"", "cpu", "cuda", "invalid"} {
		t.Setenv("TRICKPLAY_HWACCEL", mode)
		c, err := Load()
		if (err != nil) != (mode == "invalid") || c.PreviewCUDA != (mode == "cuda") {
			t.Fatal(mode, err)
		}
	}
}

func TestCacheLimits(t *testing.T) {
	for k, v := range map[string]string{"DATABASE_URL": "postgres://localhost", "PUBLIC_ORIGIN": "https://localhost", "MEILI_URL": "http://localhost:7700", "CACHE_MAX_MIB": "100", "CACHE_MIN_FREE_MIB": "5"} {
		t.Setenv(k, v)
	}
	c, err := Load()
	if err != nil || c.CacheMax != 100<<20 || c.CacheReserve != 5<<20 {
		t.Fatal(err, c.CacheMax, c.CacheReserve)
	}
	for _, bad := range []string{"-1", "0", "12GB", "99999999999999999999"} {
		t.Setenv("CACHE_MAX_MIB", bad)
		if _, err := Load(); err == nil {
			t.Fatal("invalid limit accepted", bad)
		}
	}
}
