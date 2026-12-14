package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
)

type Vault struct{ a cipher.AEAD }

func New(key string) (*Vault, error) {
	raw, e := hex.DecodeString(key)
	if e != nil || len(raw) != 32 {
		return nil, errors.New("ENCRYPTION_KEY must be 32 bytes encoded as hex")
	}
	b, e := aes.NewCipher(raw)
	if e != nil {
		return nil, e
	}
	a, e := cipher.NewGCM(b)
	return &Vault{a}, e
}
func aad(id int64) []byte { return []byte(fmt.Sprintf("whisparr_instances:%d", id)) }
func (v *Vault) Seal(id int64, key string) []byte {
	n := make([]byte, v.a.NonceSize())
	rand.Read(n)
	return v.a.Seal(append([]byte{1}, n...), n, []byte(key), aad(id))
}
func (v *Vault) Open(id int64, data []byte) (string, error) {
	end := 1 + v.a.NonceSize()
	if len(data) <= end+v.a.Overhead() || data[0] != 1 {
		return "", errors.New("invalid envelope")
	}
	p, e := v.a.Open(nil, data[1:end], data[end:], aad(id))
	return string(p), e
}
