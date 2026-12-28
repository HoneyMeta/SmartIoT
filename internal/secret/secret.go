// Package secret encrypts stored credentials (AES-256-GCM) with the key of this installation.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
)

const prefix = "enc:"

// Mask is what the API shows instead of a stored credential. Sending it back means "unchanged".
const Mask = "••••••"

// Parallel test servers share the process. Publish state to readers under the same lock.
var (
	initMu  sync.RWMutex
	aead    cipher.AEAD
	signKey []byte
)

// Init sets the key. Call it once before anything else.
func Init(key string) error {
	initMu.Lock()
	defer initMu.Unlock()
	h := sha256.Sum256([]byte(key))
	k := sha256.Sum256([]byte("sign:" + key))
	signKey = k[:]
	b, err := aes.NewCipher(h[:])
	if err != nil {
		return err
	}
	aead, err = cipher.NewGCM(b)
	return err
}

// Enc encrypts s; empty and already encrypted values stay as they are.
func Enc(s string) string {
	initMu.RLock()
	defer initMu.RUnlock()
	if s == "" || strings.HasPrefix(s, prefix) {
		return s
	}
	n := make([]byte, aead.NonceSize())
	if _, err := rand.Read(n); err != nil {
		panic(err)
	}
	return prefix + base64.RawStdEncoding.EncodeToString(aead.Seal(n, n, []byte(s), nil))
}

// Dec returns the clear text. Values stored before encryption come back unchanged.
func Dec(s string) (string, error) {
	initMu.RLock()
	defer initMu.RUnlock()
	if !strings.HasPrefix(s, prefix) {
		return s, nil
	}
	b, err := base64.RawStdEncoding.DecodeString(s[len(prefix):])
	if err != nil || len(b) < aead.NonceSize() {
		return "", errors.New("damaged credential")
	}
	p, err := aead.Open(nil, b[:aead.NonceSize()], b[aead.NonceSize():], nil)
	if err != nil {
		return "", errors.New("credential was encrypted with another key (secret.key changed?)")
	}
	return string(p), nil
}

// Must is Dec for places where a damaged credential simply fails the login that follows.
func Must(s string) string {
	v, _ := Dec(s)
	return v
}

var secretKey = regexp.MustCompile(`(?i)(password|passwd|secret|token|private|apikey|api_key|accesskey|access_key|pwd)$`)

// IsKey reports whether a config key holds a credential.
func IsKey(k string) bool { return secretKey.MatchString(k) }

func walk(v any, f func(string) string) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if s, ok := e.(string); ok && IsKey(k) {
				x[k] = f(s)
			} else {
				x[k] = walk(e, f)
			}
		}
	case []any:
		for i, e := range x {
			x[i] = walk(e, f)
		}
	}
	return v
}

func transform(doc []byte, f func(string) string) []byte {
	if len(doc) == 0 {
		return doc
	}
	var v any
	if json.Unmarshal(doc, &v) != nil {
		return doc
	}
	b, err := json.Marshal(walk(v, f))
	if err != nil {
		return doc
	}
	return b
}

// EncJSON encrypts the credentials inside a config document. Masked values are taken from old.
func EncJSON(doc, old []byte) []byte {
	var prev map[string]any
	_ = json.Unmarshal(old, &prev)
	var cur map[string]any
	if json.Unmarshal(doc, &cur) == nil {
		for k, v := range cur {
			if v == Mask {
				cur[k] = prev[k]
			}
		}
		doc, _ = json.Marshal(cur)
	}
	return transform(doc, Enc)
}

func DecJSON(doc []byte) []byte { return transform(doc, Must) }

func MaskJSON(doc []byte) []byte {
	return transform(doc, func(s string) string {
		if s == "" {
			return ""
		}
		return Mask
	})
}

// Sign returns a hexadecimal HMAC of s under the key of this installation.
func Sign(s string) string {
	initMu.RLock()
	defer initMu.RUnlock()
	m := hmac.New(sha256.New, signKey)
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}
