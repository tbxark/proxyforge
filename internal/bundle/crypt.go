// Package bundle packs the proxygen output folder into one encrypted text and serves it over HTTP. The format is the one
// of bundle/src/crypt.js and of the Cloudflare worker in ../configs, so the same URLs and tokens work for both.
package bundle

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

const (
	saltLength       = 16
	ivLength         = 12
	gcmTagSize       = 16
	keyLength        = 32
	pbkdf2Iterations = 100000
)

// Encrypt returns base64(salt | iv | ciphertext+tag): AES-256-GCM with a key derived from password by PBKDF2-SHA256.
func Encrypt(text, password string) (string, error) {
	salt := make([]byte, saltLength)
	iv := make([]byte, ivLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	gcm, err := newGCM(password, salt)
	if err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, iv, []byte(text), nil)
	out := make([]byte, 0, len(salt)+len(iv)+len(sealed))
	out = append(out, salt...)
	out = append(out, iv...)
	out = append(out, sealed...)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt reverses Encrypt. A wrong password and corrupted data both fail the GCM tag check.
func Decrypt(encoded, password string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	if len(data) < saltLength+ivLength+gcmTagSize {
		return "", errors.New("bundle: ciphertext too short")
	}
	salt := data[:saltLength]
	iv := data[saltLength : saltLength+ivLength]
	gcm, err := newGCM(password, salt)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, iv, data[saltLength+ivLength:], nil)
	if err != nil {
		return "", errors.New("bundle: wrong token or corrupted data")
	}
	return string(plain), nil
}

func newGCM(password string, salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, keyLength)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
