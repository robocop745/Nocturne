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
}
