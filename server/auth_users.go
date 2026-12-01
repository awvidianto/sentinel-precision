package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/awvidianto/sentinel-precision/db"
)

// Portal account management. Every route here is operator-only by construction:
// the admin allowlist (roles.go) does not list them, so an admin gets 403 from
// requireAuth before reaching a handler.

const maxUserRequestBytes = 16 << 10

// changeOwnPassword lets an authenticated admin replace its own password. The
// operator path keeps using authChangePassword, which rotates the global
// credential instead of a row.
func (s *Server) changeOwnPassword(w http.ResponseWriter, r *http.Request, who actor) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	if wait := s.passwordChangeWait(r); wait > 0 {
		secs := int((wait + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeErr(w, 429, fmt.Sprintf("Too many password change attempts, try again in %d seconds", secs))
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "Invalid request format")
		return
	}
	if msg := validatePassword(req.NewPassword); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	user, err := pg.UserByID(who.ID)
	if err != nil {
		writeErr(w, 404, "Account not found")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.OldPassword)); err != nil {
		writeErr(w, 401, "Current password is wrong")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, 500, "Password encryption failed")
		return
	}
	if err := pg.SetUserPassword(user.ID, string(hash)); err != nil {
		writeErr(w, 500, "Save failed: "+err.Error())
		return
	}
	userStates.invalidate(user.ID)
	s.passwordChangeReset(r)
	// The old token is now below the new token version, so hand back a fresh one
	// instead of logging the caller out mid-session.
	version, disabled, role, err := pg.UserAuthState(user.ID)
	if err != nil || disabled {
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	tok, err := signSession(s.jwtKey, actor{ID: user.ID, Username: user.Username, Role: role}, version)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "token": tok})
}

type userRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	Role        string `json:"role"`
	Disabled    *bool  `json:"disabled"`
	NewPassword string `json:"new_password"`
}

func decodeUserRequest(w http.ResponseWriter, r *http.Request) (*userRequest, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUserRequestBytes)
	var req userRequest
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "Invalid request format")
		return nil, false
	}
	return &req, true
}

func writeUserError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrUserInvalid), errors.Is(err, db.ErrLastUserDisabled):
		writeErr(w, 400, err.Error())
	case errors.Is(err, db.ErrUsernameTaken):
		writeErr(w, 409, "username already exists")
	case errors.Is(err, db.ErrUserNotFound):
		writeErr(w, 404, "Account not found")
	default:
		writeErr(w, 500, err.Error())
	}
}

// GET /api/users
func (s *Server) listUsers(w http.ResponseWriter, _ *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	users, err := pg.ListUsers()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"users": users})
}

// POST /api/users — the operator creates a portal account.
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	req, ok := decodeUserRequest(w, r)
	if !ok {
		return
	}
	if msg := validatePassword(req.Password); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, 500, "Password encryption failed")
		return
	}
	user, err := pg.CreateUser(req.Username, string(hash), req.Role, actorFrom(r).Username)
	if err != nil {
		writeUserError(w, err)
		return
	}
	writeJSON(w, 201, user)
}

// PATCH /api/users/{id} — enable/disable an account.
func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	req, ok := decodeUserRequest(w, r)
	if !ok {
		return
	}
	if req.Disabled != nil {
		if err := pg.SetUserDisabled(id, *req.Disabled); err != nil {
			writeUserError(w, err)
			return
		}
		userStates.invalidate(id)
	}
	user, err := pg.UserByID(id)
	if err != nil {
		writeUserError(w, err)
		return
	}
	writeJSON(w, 200, user)
}

// POST /api/users/{id}/password — the operator sets another account's password.
func (s *Server) setUserPassword(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	req, ok := decodeUserRequest(w, r)
	if !ok {
		return
	}
	if req.NewPassword == "" {
		writeErr(w, 400, "new_password is required")
		return
	}
	if msg := validatePassword(req.NewPassword); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, 500, "Password encryption failed")
		return
	}
	if err := pg.SetUserPassword(id, string(hash)); err != nil {
		writeUserError(w, err)
		return
	}
	userStates.invalidate(id)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// DELETE /api/users/{id}
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "bad user id")
		return
	}
	if err := pg.DeleteUser(id); err != nil {
		writeUserError(w, err)
		return
	}
	userStates.invalidate(id)
	writeJSON(w, 200, map[string]any{"deleted": true})
}
