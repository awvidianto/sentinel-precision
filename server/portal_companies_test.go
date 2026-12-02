package server

import (
	"fmt"
	"testing"

	"github.com/awvidianto/sentinel-precision/db"
)

// newCompany creates a company through the API and registers cleanup.
func newCompany(t *testing.T, g *gateServer, token, name string) int64 {
	t.Helper()
	code, body := asDo(t, g, token, "POST", "/api/companies", `{"name":"`+name+`"}`)
	if code != 201 {
		t.Fatalf("create company: %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	t.Cleanup(func() { _, _ = g.m.pg.Exec(`DELETE FROM companies WHERE id=$1`, id) })
	return id
}

func TestAdminCompanyIsCreatedAsClient(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.client", "rahasia-admin-client")

	id := newCompany(t, g, tok, "PT Contoh Klien")

	code, body := asDo(t, g, tok, "GET", "/api/portal/companies", "")
	if code != 200 {
		t.Fatalf("portal companies: %d %v", code, body)
	}
	found := false
	for _, row := range body["companies"].([]any) {
		if int64(row.(map[string]any)["id"].(float64)) == id {
			found = true
		}
	}
	if !found {
		t.Fatalf("company %d missing from the portal list: %v", id, body)
	}
}

func TestAdminCannotReachNonClientCompany(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.scope", "rahasia-admin-scope")
	// The operator creates an internal company that is not a client.
	id := newCompany(t, g, g.token, "Internal Bukan Klien")

	code, _ := asDo(t, g, tok, "GET", "/api/companies/"+itoa(id)+"/hosts", "")
	if code != 404 {
		t.Fatalf("hosts of a non-client company = %d, want 404", code)
	}
	code, _ = asDo(t, g, tok, "POST", "/api/companies/"+itoa(id)+"/hosts", `{"hostname":"app.contoh.id"}`)
	if code != 404 {
		t.Fatalf("adding a host to a non-client company = %d, want 404", code)
	}
}

func TestHostNormalizationValidationAndQuota(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.host", "rahasia-admin-host")
	id := newCompany(t, g, tok, "PT Host Uji")
	base := "/api/companies/" + itoa(id) + "/hosts"

	code, body := asDo(t, g, tok, "POST", base, `{"hostname":"https://App.Contoh.ID/"}`)
	if code != 201 {
		t.Fatalf("create host: %d %v", code, body)
	}
	host := body["host"].(map[string]any)
	if host["hostname"] != "app.contoh.id" {
		t.Fatalf("hostname = %v, want the normalized form", host["hostname"])
	}
	if code, _ := asDo(t, g, tok, "POST", base, `{"hostname":"app.contoh.id"}`); code != 409 {
		t.Fatalf("duplicate host = %d, want 409", code)
	}
	if code, body := asDo(t, g, tok, "POST", base, `{"hostname":"*.contoh.id"}`); code != 400 {
		t.Fatalf("wildcard host = %d %v, want 400", code, body)
	}
	if code, body := asDo(t, g, tok, "POST", base, `{"hostname":"bukan host"}`); code != 400 {
		t.Fatalf("invalid host = %d %v, want 400", code, body)
	}

	// The quota is soft: the sixth host is accepted and flagged.
	for i := 2; i <= db.HostQuotaPerMonth+1; i++ {
		code, body := asDo(t, g, tok, "POST", base, fmt.Sprintf(`{"hostname":"h%d.contoh.id"}`, i))
		if code != 201 {
			t.Fatalf("host %d: %d %v", i, code, body)
		}
		if i == db.HostQuotaPerMonth+1 && body["over_quota"] != true {
			t.Fatalf("host past the quota did not warn: %v", body)
		}
	}

	code, list := asDo(t, g, tok, "GET", base, "")
	if code != 200 || list["used"].(float64) != float64(db.HostQuotaPerMonth+1) {
		t.Fatalf("host list = %d %v", code, list)
	}
}

func TestRetireHostKeepsHistory(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.retire", "rahasia-admin-retire")
	id := newCompany(t, g, tok, "PT Retire Uji")
	base := "/api/companies/" + itoa(id) + "/hosts"

	code, body := asDo(t, g, tok, "POST", base, `{"hostname":"lama.contoh.id"}`)
	if code != 201 {
		t.Fatalf("create host: %d %v", code, body)
	}
	hostID := int64(body["host"].(map[string]any)["id"].(float64))

	if code, body := asDo(t, g, tok, "DELETE", "/api/hosts/"+itoa(hostID), ""); code != 200 {
		t.Fatalf("retire host: %d %v", code, body)
	}
	_, list := asDo(t, g, tok, "GET", base, "")
	hosts := list["hosts"].([]any)
	if len(hosts) != 1 || hosts[0].(map[string]any)["status"] != "retired" {
		t.Fatalf("retired host not kept as history: %v", hosts)
	}
	// A retired host frees its name for a new row.
	if code, _ := asDo(t, g, tok, "POST", base, `{"hostname":"lama.contoh.id"}`); code != 201 {
		t.Fatalf("re-adding a retired host = %d, want 201", code)
	}
}

func TestCompanyProfileUpdates(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.profil", "rahasia-admin-profil")
	id := newCompany(t, g, tok, "PT Profil Uji")

	code, body := asDo(t, g, tok, "PATCH", "/api/companies/"+itoa(id)+"/profile",
		`{"industry":"e-commerce","region":"Indonesia","scale":"100k+ users"}`)
	if code != 200 {
		t.Fatalf("profile update: %d %v", code, body)
	}
	if body["industry"] != "e-commerce" || body["scale"] != "100k+ users" {
		t.Fatalf("profile not stored: %v", body)
	}
}

func TestOperatorCanToggleClientFlag(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.flag", "rahasia-admin-flag")
	id := newCompany(t, g, tok, "PT Flag Uji")

	if code, body := asDo(t, g, tok, "POST", "/api/companies/"+itoa(id)+"/client", `{"is_client":false}`); code != 200 {
		t.Fatalf("admin toggle = %d %v", code, body)
	}
	if code, _ := asDo(t, g, tok, "GET", "/api/companies/"+itoa(id)+"/hosts", ""); code != 404 {
		t.Fatalf("unmarked company still reachable = %d", code)
	}
	if code, body := g.do(t, "POST", "/api/companies/"+itoa(id)+"/client", `{"is_client":true}`); code != 200 {
		t.Fatalf("operator re-mark = %d %v", code, body)
	}
	if code, _ := asDo(t, g, tok, "GET", "/api/companies/"+itoa(id)+"/hosts", ""); code != 200 {
		t.Fatalf("re-marked company unreachable = %d", code)
	}
}
