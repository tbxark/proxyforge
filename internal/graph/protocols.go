package graph

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"regexp"
	"slices"

	"uuid"
)

// shadowsocksKeyLength is the key size, in bytes, of each cipher. The 2022 ciphers take a base64 key of exactly that
// size; the older ones take any password (0 here).
var shadowsocksKeyLength = map[string]int{
	"2022-blake3-aes-128-gcm":       16,
	"2022-blake3-aes-256-gcm":       32,
	"2022-blake3-chacha20-poly1305": 32,
	"aes-128-gcm":                   0,
	"aes-256-gcm":                   0,
	"chacha20-ietf-poly1305":        0,
}

// shadowsocksMethods lists the ciphers in the order the UI offers them: the 2022 ciphers first.
var shadowsocksMethods = []string{"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305", "aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305"}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// surgeShadowsocksCiphers are the ciphers Surge's ss line takes; it rejects the rest, e.g. 2022-blake3-chacha20-poly1305.
var surgeShadowsocksCiphers = []string{"aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305", "2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm"}

var snellModes = []string{"default", "unshaped", "unsafe-raw"}

const (
	DefaultHysteriaMbps = 100
	DefaultIPVersion    = "v4-only"
	DefaultBlockQuic    = "on"
)

var (
	surgeIPVersions = []string{"v4-only", "v6-only", "dual", "prefer-v4", "prefer-v6", "none"}
	surgeBlockQuics = []string{"on", "off", "auto", "none"}
)

func effectiveIPVersion(data *ProxyData) string {
	if data == nil || data.IPVersion == "" {
		return DefaultIPVersion
	}
	if data.IPVersion == "none" {
		return ""
	}
	return data.IPVersion
}

func effectiveBlockQuic(data *ProxyData) string {
	if data == nil || data.BlockQuic == "" {
		return DefaultBlockQuic
	}
	if data.BlockQuic == "none" {
		return ""
	}
	return data.BlockQuic
}

func snellMode(data *ProxyData) string {
	if data == nil {
		return "default"
	}
	if raw, ok := data.Options.Get("mode"); ok {
		if mode, ok := raw.(string); ok && mode != "" {
			return mode
		}
	}
	return "default"
}

// usesUUID reports whether the protocol identifies its users by UUID.
func usesUUID(protocol string) bool {
	return protocol == "vless" || protocol == "vmess" || protocol == "tuic"
}

// takesPassword reports whether the protocol authenticates with a password (or PSK). vless and vmess use only a UUID.
func takesPassword(protocol string) bool {
	return !slices.Contains([]string{"vless", "vmess"}, protocol)
}

// NewSecret returns a random credential: a UUID for vless, vmess and tuic, or a key for one of the shadowsocks ciphers.
// Only randomness is read; nothing is stored.
func NewSecret(kind string) (string, error) {
	if kind == "uuid" {
		return uuid.NewV4().String(), nil
	}
	size, ok := shadowsocksKeyLength[kind]
	if !ok {
		return "", fmt.Errorf("unknown secret kind %q", kind)
	}
	if size == 0 {
		size = 16
	}
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// shadowsocksKeyError says why a password is not a usable key for the cipher, or "" when it is.
func shadowsocksKeyError(method, password string) string {
	size, ok := shadowsocksKeyLength[method]
	if !ok {
		return fmt.Sprintf("unknown cipher %q", method)
	}
	if size == 0 {
		return ""
	}
	key, err := base64.StdEncoding.DecodeString(password)
	if err != nil || len(key) != size {
		return fmt.Sprintf("the key must be %d bytes in base64 for %s", size, method)
	}
	return ""
}
