package server

import (
	"strings"
	"testing"
)

func TestScheduleRoundTripAndDefaults(t *testing.T) {
	g := draftServer(t)
	tok := adminToken(t, g, "staf.sch", "rahasia-admin-sch")
	_, hostID := newHostedCompany(t, g, tok, "PT Jadwal Uji", "app.jadwal.id")

	code, body := asDo(t, g, tok, "GET", "/api/hosts/"+itoa(hostID)+"/schedule", "")
	if code != 200 {
		t.Fatalf("default schedule: %d %v", code, body)
	}
	sch := body["schedule"].(map[string]any)
	if sch["rate_rps"].(float64) != 10 || sch["enabled"] != true {
		t.Fatalf("defaults = %v", sch)
	}

	code, body = g.do(t, "PUT", "/api/hosts/"+itoa(hostID)+"/schedule",
		`{"weekday":3,"window_start":"02:00","window_end":"04:00","rate_rps":5,"timebox":"2 sesi"}`)
	if code != 200 {
		t.Fatalf("put schedule: %d %v", code, body)
	}
	_, got := asDo(t, g, tok, "GET", "/api/hosts/"+itoa(hostID)+"/schedule", "")
	if got["schedule"].(map[string]any)["weekday"].(float64) != 3 {
		t.Fatalf("schedule not stored: %v", got)
	}

	if code, body := g.do(t, "PUT", "/api/hosts/"+itoa(hostID)+"/schedule",
		`{"weekday":9,"window_start":"02:00","window_end":"04:00"}`); code != 400 {
		t.Fatalf("bad weekday = %d %v", code, body)
	}
	if code, body := g.do(t, "PUT", "/api/hosts/"+itoa(hostID)+"/schedule",
		`{"weekday":3,"window_start":"04:00","window_end":"02:00"}`); code != 400 {
		t.Fatalf("reversed window = %d %v", code, body)
	}
}

func TestKillSwitchPausesLiveTasks(t *testing.T) {
	g := draftServer(t)
	tok := adminToken(t, g, "staf.kill", "rahasia-admin-kill")
	companyID, hostID := newHostedCompany(t, g, tok, "PT Kill Uji", "app.kill.id")

	_, body := asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostID)+`}`)
	taskID := body["id"].(string)

	code, res := g.do(t, "POST", "/api/portal/companies/"+itoa(companyID)+"/kill", "")
	if code != 200 || res["paused"].(float64) < 1 {
		t.Fatalf("kill = %d %v", code, res)
	}
	if task, _ := g.m.Task(taskID); !task.Paused {
		t.Fatal("task still running after the kill switch")
	}
}

func TestCredentialsAreReusedOnNewDraft(t *testing.T) {
	g := draftServer(t)
	tok := adminToken(t, g, "staf.reuse", "rahasia-admin-reuse")
	_, hostID := newHostedCompany(t, g, tok, "PT Reuse Uji", "app.reuse.id")

	_, first := asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostID)+`}`)
	firstID := mustInt(first["id"].(string))
	task, _ := g.m.Task(first["id"].(string))
	if _, err := g.m.pg.Exec(`INSERT INTO task_credentials(task_id, domain, username, password, source)
VALUES ($1,'app.reuse.id','sp-uji-1','rahasia','agent')`, firstID); err != nil {
		t.Fatal(err)
	}
	// A finished run frees the host for a new draft.
	if _, err := g.m.pg.Exec(`UPDATE tasks SET status='done' WHERE id=$1`, firstID); err != nil {
		t.Fatal(err)
	}
	_ = task

	code, second := asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostID)+`}`)
	if code != 201 {
		t.Fatalf("second draft: %d %v", code, second)
	}
	var n int
	if err := g.m.pg.QueryRow(`SELECT count(*) FROM task_credentials WHERE task_id=$1 AND username='sp-uji-1'`,
		mustInt(second["id"].(string))).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("reused credentials = %d, want 1", n)
	}
}

func TestHistoryListsRunsPerHost(t *testing.T) {
	g := draftServer(t)
	tok := adminToken(t, g, "staf.hist", "rahasia-admin-hist")
	_, hostID := newHostedCompany(t, g, tok, "PT Hist Uji", "app.hist.id")
	asDo(t, g, tok, "POST", "/api/portal/tasks", `{"host_id":`+itoa(hostID)+`}`)

	code, body := asDo(t, g, tok, "GET", "/api/hosts/"+itoa(hostID)+"/history", "")
	if code != 200 || body["host"] != "app.hist.id" {
		t.Fatalf("history = %d %v", code, body)
	}
	runs := body["runs"].([]any)
	if len(runs) != 1 || runs[0].(map[string]any)["approval_status"] != "pending" {
		t.Fatalf("runs = %v", runs)
	}
	if !strings.Contains(body["host"].(string), "app.hist.id") {
		t.Fatal("host mismatch")
	}
}
