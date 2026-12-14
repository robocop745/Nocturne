package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"golang.org/x/crypto/argon2"
	"strings"
)

const prefix = "$argon2id$v=19$m=65536,t=3,p=2$"

var encoding = base64.RawStdEncoding

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 3, 65536, 2, 32)
}
func Hash(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	return prefix + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(derive(password, salt))
}
func Verify(encoded, password string) bool {
	body, ok := strings.CutPrefix(encoded, prefix)
	if !ok {
		return false
	}
	a, b, ok := strings.Cut(body, "$")
	if !ok {
		return false
	}
	salt, err := encoding.DecodeString(a)
	if err != nil || len(salt) != 16 {
		return false
	}
	hash, err := encoding.DecodeString(b)
	if err != nil || len(hash) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(hash, derive(password, salt)) == 1
}
