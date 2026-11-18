// Package bundle packs the proxygen output folder into one AES-256-GCM encrypted text (HKDF-SHA256) and serves it
// over HTTP.
package bundle

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

const (
	saltLength = 16
	ivLength   = 12
	gcmTagSize = 16
	keyLength  = 32
	hkdfInfo   = "proxygen-bundle-v2"
)

// Encrypt returns base64(salt | iv | ciphertext+tag): AES-256-GCM with a key derived from token by HKDF-SHA256.
func Encrypt(text, token string) (string, error) {
	if token == "" {
		return "", errors.New("bundle: token is empty")
	}
	salt := make([]byte, saltLength)
	iv := make([]byte, ivLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	gcm, err := newGCM(token, salt)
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

// Decrypt reverses Encrypt. A wrong token and corrupted data both fail the GCM tag check.
func Decrypt(encoded, token string) (string, error) {
	if token == "" {
		return "", errors.New("bundle: token is empty")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	if len(data) < saltLength+ivLength+gcmTagSize {
		return "", errors.New("bundle: ciphertext too short")
	}
	salt := data[:saltLength]
	iv := data[saltLength : saltLength+ivLength]
	gcm, err := newGCM(token, salt)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, iv, data[saltLength+ivLength:], nil)
	if err != nil {
		return "", errors.New("bundle: wrong token or corrupted data")
	}
	return string(plain), nil
}

func newGCM(token string, salt []byte) (cipher.AEAD, error) {
	if token == "" {
		return nil, errors.New("bundle: token is empty")
	}
	key, err := hkdf.Key(sha256.New, []byte(token), salt, hkdfInfo, keyLength)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
