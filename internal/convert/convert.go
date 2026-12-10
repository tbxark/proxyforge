// Package convert renders client proxies as Surge lines and mihomo proxy lists with sub-store-convert, the Sub-Store
// conversion core running in an embedded JavaScript VM.
package convert

import (
	"fmt"
	"strings"
	"sync"

	"github.com/tbxark/proxyforge/internal/jsonobj"
	subconvert "github.com/tbxark/sub-store-convert/v2/packages/embed"
)

var (
	shared     *subconvert.Converter
	sharedErr  error
	sharedOnce sync.Once
)

// Surge renders Clash-style proxies as Surge `name = type, ...` lines, one per proxy, without a section header.
func Surge(proxies []jsonobj.Obj) (string, error) {
	return render(proxies, "surge", func(out, name string) bool {
		return strings.Contains("\n"+out, "\n"+name+"=")
	})
}

// Mihomo renders Clash-style proxies as a `proxies:` list for a mihomo proxy-provider.
func Mihomo(proxies []jsonobj.Obj) (string, error) {
	return render(proxies, "mihomo", func(out, name string) bool {
		return strings.Contains(out, `"name":`+jsonobj.Quote(name))
	})
}

// render converts the proxies and fails, naming them, when the converter drops any: a subscription must never lose a
// node without saying so. kept reports whether the output has the proxy called name.
func render(proxies []jsonobj.Obj, target string, kept func(out, name string) bool) (string, error) {
	sharedOnce.Do(func() { shared, sharedErr = subconvert.New() })
	if sharedErr != nil {
		return "", sharedErr
	}
	raw, err := jsonobj.Compact(map[string]any{"proxies": proxies})
	if err != nil {
		return "", err
	}
	out, err := shared.Convert(string(raw), target, nil)
	if err != nil {
		return "", fmt.Errorf("sub-store-convert (%s): %w", target, err)
	}
	var dropped []string
	for _, p := range proxies {
		name, _ := p.Get("name")
		if !kept(out, fmt.Sprint(name)) {
			dropped = append(dropped, fmt.Sprint(name))
		}
	}
	if len(dropped) > 0 {
		return "", fmt.Errorf("sub-store-convert (%s) dropped %s", target, strings.Join(dropped, ", "))
	}
	return out, nil
}
