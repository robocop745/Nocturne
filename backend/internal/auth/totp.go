package auth

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"time"
)

// TOTP uses the RFC 6238 SHA-1 profile supported by authenticator apps.
func Code(key []byte, counter int64) string {
	h := hmac.New(sha1.New, key)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(counter)))
	b := h.Sum(nil)
	offset := b[len(b)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(b[offset:])&0x7fffffff)%1000000)
}
func Counter(secret, code string, at time.Time) int64 {
	key, e := base32.StdEncoding.DecodeString(secret)
	if e != nil || len(key) != 20 || len(code) != 6 {
		return -1
	}
	for _, shift := range []int64{0, -1, 1} {
		c := at.Unix()/30 + shift
		if hmac.Equal([]byte(Code(key, c)), []byte(code)) {
			return c
		}
	}
	return -1
}
