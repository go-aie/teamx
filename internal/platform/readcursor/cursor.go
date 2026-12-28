// Package readcursor keeps native continuations private to one reader.
// Restarting the reader expires all outstanding pages.
package readcursor

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"time"
)

type Codec struct{ seal cipher.AEAD }

func New() Codec {
	var key [32]byte
	rand.Read(key[:])
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}
	seal, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return Codec{seal}
}

type envelope struct {
	Expires int64
	Value   any
}

// Scope is the caller's immutable account and access evidence.
func (c Codec) Seal(value any, scope []byte) string {
	b, err := json.Marshal(envelope{time.Now().Add(15 * time.Minute).Unix(), value})
	if err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(c.seal.Seal(nil, nil, b, scope))
}

func (c Codec) Open(s string, scope []byte, value any) bool {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return false
	}
	b, err = c.seal.Open(nil, nil, b, scope)
	e := envelope{Value: value}
	return err == nil && json.Unmarshal(b, &e) == nil && e.Expires > time.Now().Unix()
}
