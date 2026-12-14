package crypto

import (
	"bytes"
	"strings"
	"testing"
)

func TestVault(t *testing.T) {
	v, e := New(strings.Repeat("ab", 32))
	if e != nil {
		t.Fatal(e)
	}
	b := v.Seal(5, "test")
	if bytes.Equal(b, v.Seal(5, "test")) {
		t.Fatal("nonce reuse")
	}
	if s, e := v.Open(5, b); e != nil || s != "test" {
		t.Fatal(e)
	}
	if _, e = v.Open(6, b); e == nil {
		t.Fatal("accepted different instance")
	}
	b[15] ^= 1
	if _, e = v.Open(5, b); e == nil {
		t.Fatal("tampered ciphertext")
	}
}
