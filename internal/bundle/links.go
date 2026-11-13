package bundle

import (
	"net/url"
	"strings"
)

// Link is one file of the bundle and the address that serves it.
type Link struct {
	Path string
	URL  string
}

// Links returns the address of every file: base/{AUTH_TOKEN}/{path}, with ?token= added when a SPECIFIC_TOKEN covers
// the file. The path keeps its slashes; every other character is escaped.
func Links(base string, key Key, files []string) []Link {
	base = strings.TrimSuffix(base, "/") + "/" + url.PathEscape(key.AuthToken)
	links := make([]Link, 0, len(files))
	for _, name := range files {
		segments := strings.Split(name, "/")
		for i, segment := range segments {
			segments[i] = url.PathEscape(segment)
		}
		link := base + "/" + strings.Join(segments, "/")
		if token, ok := key.specificFor(name); ok {
			link += "?token=" + url.QueryEscape(token)
		}
		links = append(links, Link{Path: name, URL: link})
	}
	return links
}
