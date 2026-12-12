package server

import "github.com/snopoke/gumption/internal/identity"

// RouteActions exposes each route's permission and body rule to the tests.
func RouteActions() map[string]struct {
	Action   identity.Action
	JSONBody bool
} {
	out := make(map[string]struct {
		Action   identity.Action
		JSONBody bool
	}, len(routes))
	for p, r := range routes {
		out[p] = struct {
			Action   identity.Action
			JSONBody bool
		}{r.action, r.jsonBody}
	}
	return out
}
