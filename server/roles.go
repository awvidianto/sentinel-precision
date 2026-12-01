package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/awvidianto/sentinel-precision/db"
)

// actor is the authenticated caller of one request, filled in by requireAuth and
// read by handlers that need to know who is acting (approver, created_by, ...).
type actor struct {
	ID       int64  // 0 for the operator credential, which is not a users row
	Username string // "operator" for the operator credential
	Role     string
}

func (a actor) IsOperator() bool { return a.Role == db.RoleOperator }

// operatorActor is the identity of the settings-based operator credential.
var operatorActor = actor{ID: 0, Username: "operator", Role: db.RoleOperator}

type actorCtxKey struct{}

func withActor(ctx context.Context, a actor) context.Context {
	return context.WithValue(ctx, actorCtxKey{}, a)
}

// actorFrom returns the request's authenticated actor; the zero actor when
// requireAuth was bypassed (auth routes, health probes).
func actorFrom(r *http.Request) actor {
	if a, ok := r.Context().Value(actorCtxKey{}).(actor); ok {
		return a
	}
	return actor{}
}

// requireRole wraps h so only the given roles may call it. It runs after
// requireAuth, which is what put the actor in the context.
func (s *Server) requireRole(roles ...string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(roles))
	for _, role := range roles {
		allowed[role] = true
	}
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who := actorFrom(r)
			if who.Role == "" {
				writeErr(w, http.StatusUnauthorized, "Unauthorized")
				return
			}
			if !allowed[who.Role] {
				writeErr(w, http.StatusForbidden, "this account may not use this endpoint")
				return
			}
			h.ServeHTTP(w, r)
		})
	}
}

// adminAllowedPaths is the portal's server-side allowlist for the admin role.
// The console has hundreds of operator endpoints, so the gate is expressed as an
// allowlist applied centrally in requireAuth rather than a wrapper per route: a
// newly added console route is operator-only until it is listed here, which fails
// closed. Entries are method + path prefix pairs.
//
// Grows per phase: F1 read-only company/task/report surfaces, F2 adds the host and
// document mutations, F5 the approval actions.
var adminAllowedPaths = []struct {
	method string // "" matches every method
	prefix string
}{
	{"GET", "/api/me"},
	{"POST", "/api/me/password"},
	{"GET", "/api/health"},
	{"GET", "/api/stats"},
	{"GET", "/api/task-categories"},
	{"GET", "/api/portal/companies"},
	{"GET", "/api/companies"},
	{"POST", "/api/companies"},
	{"PATCH", "/api/companies"},
	{"GET", "/api/tasks"},
	{"GET", "/api/findings"},
	{"GET", "/api/activity"},
	{"GET", "/api/portal/tasks"},
	{"POST", "/api/portal/tasks"},
	{"PATCH", "/api/hosts"},
	{"GET", "/api/hosts"},
	{"DELETE", "/api/hosts"},
	{"GET", "/api/documents"},
	{"DELETE", "/api/documents"},
}

// adminAllowed reports whether the admin role may use method+path.
func adminAllowed(method, path string) bool {
	for _, rule := range adminAllowedPaths {
		if rule.method != "" && rule.method != method {
			continue
		}
		if path == rule.prefix || strings.HasPrefix(path, rule.prefix+"/") {
			return true
		}
		// Paths that continue with a segment (e.g. /api/tasks/{id}) also match a
		// prefix that itself ends in a collection name.
		if strings.HasPrefix(path, rule.prefix) && strings.HasPrefix(path[len(rule.prefix):], "/") {
			return true
		}
	}
	return false
}

// cachedUserState is a short-lived snapshot of one account's validity. A disabled
// account or a changed password therefore takes effect within the TTL instead of
// on the next token issue, while the console's polling does not hit the database
// once per request.
type cachedUserState struct {
	version  int64
	disabled bool
	role     string
	expires  time.Time
}

type userStateCache struct {
	mu  sync.Mutex
	ttl time.Duration
	m   map[int64]cachedUserState
}

func newUserStateCache(ttl time.Duration) *userStateCache {
	return &userStateCache{ttl: ttl, m: map[int64]cachedUserState{}}
}

// userStates is the process-wide account state cache.
var userStates = newUserStateCache(15 * time.Second)

// get returns the cached state, or reads and stores it when missing/expired.
func (c *userStateCache) get(d *db.DB, id int64) (cachedUserState, error) {
	c.mu.Lock()
	st, ok := c.m[id]
	c.mu.Unlock()
	if ok && time.Now().Before(st.expires) {
		return st, nil
	}
	version, disabled, role, err := d.UserAuthState(id)
	if err != nil {
		return cachedUserState{}, err
	}
	st = cachedUserState{version: version, disabled: disabled, role: role, expires: time.Now().Add(c.ttl)}
	c.mu.Lock()
	c.m[id] = st
	c.mu.Unlock()
	return st, nil
}

// invalidate drops one account's cached state after a password/disable change.
func (c *userStateCache) invalidate(id int64) {
	c.mu.Lock()
	delete(c.m, id)
	c.mu.Unlock()
}
