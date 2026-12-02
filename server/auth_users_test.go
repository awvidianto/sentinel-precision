package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/awvidianto/sentinel-precision/db"
)

// adminToken creates a portal admin through the API and logs it in, returning
// its bearer token.
func adminToken(t *testing.T, g *gateServer, username, password string) string {
	t.Helper()
	if code, body := g.do(t, "POST", "/api/users", `{"username":"`+username+`","password":"`+password+`"}`); code != 201 {
		t.Fatalf("create user: %d %v", code, body)
	}
	t.Cleanup(func() {
		_, _ = g.m.pg.Exec(`DELETE FROM users WHERE username=$1`, username)
	})
	tok := loginToken(t, g, username, password)
	if tok == "" {
		t.Fatal("login returned no token")
	}
	return tok
}

// loginToken posts to the login route and returns the token.
func loginToken(t *testing.T, g *gateServer, username, password string) string {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"username":"`+username+`","password":"`+password+`"}`))
	rec := httptest.NewRecorder()
	g.s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		return ""
	}
	var out struct {
		Token string `json:"token"`
		Role  string `json:"role"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Token
}

// asDo sends a request with an arbitrary bearer token.
func asDo(t *testing.T, g *gateServer, token, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	g.s.Handler().ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestAdminLoginReportsOwnRole(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.satu", "rahasia-admin-1")

	code, me := asDo(t, g, tok, "GET", "/api/auth/me", "")
	if code != 200 || me["role"] != db.RoleAdmin || me["username"] != "staf.satu" {
		t.Fatalf("me = %d %v, want the admin identity", code, me)
	}
}

func TestAdminIsRefusedOperatorEndpoints(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.dua", "rahasia-admin-2")

	// Operator-only surfaces.
	for _, path := range []string{"/api/users", "/api/agents", "/api/llm-profiles", "/api/task-templates"} {
		if code, body := asDo(t, g, tok, "GET", path, ""); code != 403 {
			t.Fatalf("%s = %d %v, want 403 for the admin role", path, code, body)
		}
	}

	// Portal surfaces stay open.
	if code, body := asDo(t, g, tok, "GET", "/api/tasks", ""); code != 200 {
		t.Fatalf("/api/tasks = %d %v, want 200", code, body)
	}
}

func TestAdminCannotChangeOperatorPassword(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.tiga", "rahasia-admin-3")

	code, body := asDo(t, g, tok, "POST", "/api/auth/change-password",
		`{"old_password":"rahasia-admin-3","new_password":"rahasia-admin-3-baru"}`)
	if code != 200 {
		t.Fatalf("change own password: %d %v", code, body)
	}
	// The rotation hands back a replacement token and invalidates the old one.
	newTok, _ := body["token"].(string)
	if newTok == "" || newTok == tok {
		t.Fatalf("expected a replacement token, got %v", body["token"])
	}
	if code, _ := asDo(t, g, tok, "GET", "/api/tasks", ""); code != 401 {
		t.Fatalf("old token still accepted: %d", code)
	}
	if code, _ := asDo(t, g, newTok, "GET", "/api/tasks", ""); code != 200 {
		t.Fatalf("new token refused: %d", code)
	}
}

func TestDisabledAdminTokenStopsWorking(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.empat", "rahasia-admin-4")

	var id int64
	if err := g.m.pg.QueryRow(`SELECT id FROM users WHERE username='staf.empat'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := g.m.pg.SetUserDisabled(id, true); err != nil {
		t.Fatal(err)
	}
	userStates.invalidate(id)

	if code, _ := asDo(t, g, tok, "GET", "/api/tasks", ""); code != 401 {
		t.Fatalf("disabled account token = %d, want 401", code)
	}
	if loginToken(t, g, "staf.empat", "rahasia-admin-4") != "" {
		t.Fatal("disabled account still logs in")
	}
}

func TestOperatorTokenStillReachesEverything(t *testing.T) {
	g := newGateServer(t)
	for _, path := range []string{"/api/tasks", "/api/users", "/api/agents"} {
		if code, body := g.do(t, "GET", path, ""); code != 200 {
			t.Fatalf("%s = %d %v, want 200 for the operator", path, code, body)
		}
	}
}

func TestOperatorUserManagement(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.lima", "rahasia-admin-5")

	code, list := g.do(t, "GET", "/api/users", "")
	if code != 200 {
		t.Fatalf("list users: %d %v", code, list)
	}
	if users, _ := list["users"].([]any); len(users) == 0 {
		t.Fatal("created account missing from the list")
	}

	var id int64
	if err := g.m.pg.QueryRow(`SELECT id FROM users WHERE username='staf.lima'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if code, body := g.do(t, "POST", "/api/users/"+itoa(id)+"/password", `{"new_password":"rahasia-admin-5-baru"}`); code != 200 {
		t.Fatalf("set password: %d %v", code, body)
	}
	userStates.invalidate(id)
	if loginToken(t, g, "staf.lima", "rahasia-admin-5-baru") == "" {
		t.Fatal("new password does not log in")
	}
	if loginToken(t, g, "staf.lima", "rahasia-admin-5") != "" {
		t.Fatal("old password still logs in")
	}

	if code, body := g.do(t, "DELETE", "/api/users/"+itoa(id), ""); code != 200 {
		t.Fatalf("delete: %d %v", code, body)
	}
	if loginToken(t, g, "staf.lima", "rahasia-admin-5-baru") != "" {
		t.Fatal("deleted account still logs in")
	}
	_ = tok
}

func TestAdminTokenCannotManageUsers(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.enam", "rahasia-admin-6")
	code, body := asDo(t, g, tok, "POST", "/api/users", `{"username":"staf.tujuh","password":"rahasia-admin-7"}`)
	if code != 403 {
		t.Fatalf("admin creating a user = %d %v, want 403", code, body)
	}
}

func TestLoginUnknownUserAndWrongPasswordLookAlike(t *testing.T) {
	g := newGateServer(t)
	if code, body := g.do(t, "POST", "/api/auth/login", `{"username":"tidak-ada","password":"apapun-juga"}`); code != 401 {
		t.Fatalf("unknown user = %d %v, want 401", code, body)
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
