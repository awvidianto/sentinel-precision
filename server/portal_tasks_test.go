package server

import (
	"strings"
	"testing"
)

// draftServer returns a gate server with the shipped template seeded.
func draftServer(t *testing.T) *gateServer {
	t.Helper()
	g := newGateServer(t)
	// Start from a clean template table: the seeded body is what these tests assert.
	_, _ = g.m.pg.Exec(`DELETE FROM prompt_templates`)
	g.s.seedTemplates()
	t.Cleanup(func() {
		_, _ = g.m.pg.Exec(`UPDATE tasks SET company_host_id=NULL WHERE company_host_id IS NOT NULL`)
		_, _ = g.m.pg.Exec(`DELETE FROM prompt_templates`)
	})
	return g
}

// newHostedCompany creates a client company with one active host.
func newHostedCompany(t *testing.T, g *gateServer, token, name, hostname string) (companyID, hostID int64) {
	t.Helper()
	companyID = newCompany(t, g, token, name)
	code, body := asDo(t, g, token, "POST", "/api/companies/"+itoa(companyID)+"/hosts", `{"hostname":"`+hostname+`"}`)
	if code != 201 {
		t.Fatalf("create host: %d %v", code, body)
	}
	return companyID, int64(body["host"].(map[string]any)["id"].(float64))
}

func TestTemplateSeedCreatesActiveVersion(t *testing.T) {
	g := draftServer(t)
	tmpl, err := g.m.pg.ActiveTemplate(TemplateKey)
	if err != nil || tmpl == nil {
		t.Fatalf("seed template missing: %v", err)
	}
	if !strings.Contains(tmpl.Body, "{{host}}") {
		t.Fatal("seed template lost its host placeholder")
	}
	// Seeding twice must not create another version.
	g.s.seedTemplates()
	tmpl2, _ := g.m.pg.ActiveTemplate(TemplateKey)
	if tmpl2.ID != tmpl.ID {
		t.Fatal("second seed created a new version")
	}
}

func TestDraftRequiresApprovalAndSeedsConstraints(t *testing.T) {
	g := draftServer(t)
	tok := adminToken(t, g, "staf.draft", "rahasia-admin-draft")
	companyID, hostID := newHostedCompany(t, g, tok, "PT Draf Uji", "app.draf.id")

	code, body := asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostID)+`}`)
	if code != 201 {
		t.Fatalf("create draft: %d %v", code, body)
	}
	taskID := body["id"].(string)
	if body["approval_status"] != "pending" {
		t.Fatalf("draft approval = %v, want pending", body["approval_status"])
	}

	task, ok := g.m.Task(taskID)
	if !ok {
		t.Fatal("draft task missing")
	}
	if !task.Paused {
		t.Fatal("draft must be created paused so the engine cannot start it")
	}
	if !strings.Contains(task.Description, "app.draf.id") {
		t.Fatalf("rendered description lacks the host: %s", task.Description)
	}
	if strings.Contains(task.Description, "{{") {
		t.Fatalf("unrendered placeholder left: %s", task.Description)
	}

	rows, err := g.m.pg.Query(`SELECT count(*) FROM task_constraints WHERE exploration_id=$1 AND kind='deny'`, task.ExpID)
	if err != nil {
		t.Fatal(err)
	}
	var denies int
	rows.Next()
	_ = rows.Scan(&denies)
	rows.Close()
	if denies == 0 {
		t.Fatal("deny constraints were not seeded")
	}

	// Pressing start by hand (operator) must not bypass the gate.
	if code, body := g.do(t, "POST", "/api/tasks/"+taskID+"/control", `{"action":"resume"}`); code != 409 {
		t.Fatalf("resume before approval = %d %v, want 409", code, body)
	}
	_ = companyID
}

func TestApproveResumesAndRejectParks(t *testing.T) {
	g := draftServer(t)
	tok := adminToken(t, g, "staf.gate", "rahasia-admin-gate")
	_, hostID := newHostedCompany(t, g, tok, "PT Gate Uji", "app.gate.id")

	_, body := asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostID)+`}`)
	taskID := body["id"].(string)

	if code, body := g.do(t, "POST", "/api/tasks/"+taskID+"/approval", `{"decision":"reject","reason":"surat belum lengkap"}`); code != 200 {
		t.Fatalf("reject: %d %v", code, body)
	}
	code, one := g.do(t, "GET", "/api/portal/tasks/"+taskID, "")
	if code != 200 || one["approval_status"] != "rejected" || one["rejected_reason"] != "surat belum lengkap" {
		t.Fatalf("rejected state = %d %v", code, one)
	}
	if task, _ := g.m.Task(taskID); !task.Paused {
		t.Fatal("rejected task must stay paused")
	}

	if code, body := g.do(t, "POST", "/api/tasks/"+taskID+"/approval", `{"decision":"approve"}`); code != 200 {
		t.Fatalf("approve: %d %v", code, body)
	}
	code, one = g.do(t, "GET", "/api/portal/tasks/"+taskID, "")
	if code != 200 || one["approval_status"] != "approved" || one["approved_by"] != "operator" {
		t.Fatalf("approved state = %d %v", code, one)
	}
	if _, hasPrompt := one["prompt_snapshot"]; !hasPrompt {
		t.Fatal("the operator must see the prompt snapshot")
	}
	if task, _ := g.m.Task(taskID); task.Paused {
		t.Fatal("approved task must be resumed")
	}
}

func TestBatchApproveOnlyTouchesPendingOfThatCompany(t *testing.T) {
	g := draftServer(t)
	tok := adminToken(t, g, "staf.batch", "rahasia-admin-batch")
	companyID, hostA := newHostedCompany(t, g, tok, "PT Batch Uji", "a.batch.id")
	_, hostB := newHostedCompany(t, g, tok, "PT Batch Lain", "b.batch.id")

	asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostA)+`}`)
	asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostB)+`}`)

	code, body := g.do(t, "POST", "/api/portal/tasks/approve-batch", `{"company_id":`+itoa(companyID)+`}`)
	if code != 200 || body["approved"].(float64) != 1 {
		t.Fatalf("batch approve = %d %v", code, body)
	}
	_, list := g.do(t, "GET", "/api/portal/tasks", "")
	pending := 0
	for _, row := range list["tasks"].([]any) {
		if row.(map[string]any)["approval_status"] == "pending" {
			pending++
		}
	}
	if pending != 1 {
		t.Fatalf("pending after batch = %d, want the other company's draft", pending)
	}
}

func TestTemplateValidation(t *testing.T) {
	g := draftServer(t)
	if code, body := g.do(t, "POST", "/api/prompt-templates", `{"nkey":"x","body":"tanpa heading"}`); code != 422 {
		t.Fatalf("missing sections = %d %v, want 422", code, body)
	}
	bad := `## Task category
a
## Description
{{tidak_ada}}
## Goal
b`
	code, _ := g.do(t, "POST", "/api/prompt-templates", `{"nkey":"x","body":`+jsonQuote(bad)+`}`)
	if code != 422 {
		t.Fatalf("unknown placeholder = %d, want 422", code)
	}
	good := `## Task category
a
## Description
- https://{{host}}
## Goal
b`
	if code, body := g.do(t, "POST", "/api/prompt-templates", `{"nkey":"x","body":`+jsonQuote(good)+`}`); code != 201 {
		t.Fatalf("valid template = %d %v", code, body)
	}
}

func TestPromptRefusesHostOutsideInventory(t *testing.T) {
	g := draftServer(t)
	tok := adminToken(t, g, "staf.scope2", "rahasia-admin-scope2")
	_, hostID := newHostedCompany(t, g, tok, "PT Hardcode", "app.hardcode.id")

	body := `## Task category
a
## Description
- https://lain.hardcode.id
## Goal
b`
	if code, resp := g.do(t, "POST", "/api/prompt-templates", `{"nkey":"`+TemplateKey+`","body":`+jsonQuote(body)+`}`); code != 201 {
		t.Fatalf("store template: %d %v", code, resp)
	}
	code, resp := asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostID)+`}`)
	if code != 422 || !strings.Contains(resp["error"].(string), "not in the host inventory") {
		t.Fatalf("draft with an out-of-inventory host = %d %v", code, resp)
	}
}

// jsonQuote escapes a body for a JSON request string.
func jsonQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
