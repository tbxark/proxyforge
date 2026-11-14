// Package issue is the problem report shared by the proxy graph and the client configs: what is wrong, how bad it is,
// and which canvas node it belongs to.
package issue

// Issue is a problem found while checking a canvas; NodeID points at the node it belongs to, so the UI can highlight it.
type Issue struct {
	Level   string `json:"level"` // "error" or "warning"
	NodeID  string `json:"nodeId,omitempty"`
	Message string `json:"message"`
}

// HasErrors reports whether any of the issues is an error (warnings do not count).
func HasErrors(issues []Issue) bool {
	for _, i := range issues {
		if i.Level == "error" {
			return true
		}
	}
	return false
}
