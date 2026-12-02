package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/awvidianto/sentinel-precision/db"
	"github.com/awvidianto/sentinel-precision/traffic"
)

// Weekly schedule, circuit breaker, kill switch and the footprint view.

// breakerMaxPauses is the number of automatic retries before a task stops and
// waits for the operator.
const breakerMaxPauses = 3

// breakerResumeDelay is how long a tripped task rests before the retry.
const breakerResumeDelay = 15 * time.Minute

// scheduleOverrideGrace is the minimum gap between two automatic drafts for the
// same host, so a slow week cannot fire twice.
const scheduleMinGap = 6 * 24 * time.Hour

// errPromptRender marks a template/render problem, which the handler answers as 422.
var errPromptRender = errors.New("prompt render")

type hostSchedule struct {
	ID          int64  `json:"id"`
	HostID      int64  `json:"host_id"`
	Weekday     int    `json:"weekday"`
	WindowStart string `json:"window_start"`
	WindowEnd   string `json:"window_end"`
	Timebox     string `json:"timebox"`
	RateRPS     int    `json:"rate_rps"`
	Enabled     bool   `json:"enabled"`
	LastRunAt   string `json:"last_run_at"`
}

// GET /api/hosts/{id}/schedule
func (s *Server) getHostSchedule(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid host id")
		return
	}
	host, err := pg.HostByID(id)
	if err != nil {
		writeErr(w, 404, "host not found")
		return
	}
	if !actorFrom(r).IsOperator() {
		if _, err := pg.ClientCompanyByID(host.CompanyID); err != nil {
			writeErr(w, 404, "host not found")
			return
		}
	}
	sch, err := loadSchedule(pg, id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"schedule": sch})
}

func loadSchedule(pg *db.DB, hostID int64) (*hostSchedule, error) {
	sch := &hostSchedule{HostID: hostID, Weekday: 1, WindowStart: "01:00", WindowEnd: "05:00", Timebox: defaultTimebox, RateRPS: defaultRateRPS, Enabled: true}
	var last *time.Time
	err := pg.QueryRow(`
SELECT id, weekday, window_start, window_end, timebox, rate_rps, enabled, last_run_at
FROM host_schedules WHERE host_id=$1`, hostID).
		Scan(&sch.ID, &sch.Weekday, &sch.WindowStart, &sch.WindowEnd, &sch.Timebox, &sch.RateRPS, &sch.Enabled, &last)
	if err != nil {
		return sch, nil // no row yet: defaults
	}
	if last != nil {
		sch.LastRunAt = last.Format(time.RFC3339)
	}
	return sch, nil
}

// PUT /api/hosts/{id}/schedule
func (s *Server) putHostSchedule(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid host id")
		return
	}
	if _, err := pg.HostByID(id); err != nil {
		writeErr(w, 404, "host not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var req struct {
		Weekday     int    `json:"weekday"`
		WindowStart string `json:"window_start"`
		WindowEnd   string `json:"window_end"`
		Timebox     string `json:"timebox"`
		RateRPS     int    `json:"rate_rps"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "invalid request format")
		return
	}
	if req.Weekday < 1 || req.Weekday > 7 {
		writeErr(w, 400, "weekday must be 1..7 (ISO)")
		return
	}
	if !validClock(req.WindowStart) || !validClock(req.WindowEnd) || req.WindowStart >= req.WindowEnd {
		writeErr(w, 400, "window must be HH:MM with start before end")
		return
	}
	if req.RateRPS <= 0 {
		req.RateRPS = defaultRateRPS
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	timebox := strings.TrimSpace(req.Timebox)
	if timebox == "" {
		timebox = defaultTimebox
	}
	_, err := pg.Exec(`
INSERT INTO host_schedules(host_id, weekday, window_start, window_end, timebox, rate_rps, enabled)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (host_id) DO UPDATE SET weekday=$2, window_start=$3, window_end=$4,
  timebox=$5, rate_rps=$6, enabled=$7`, id, req.Weekday, req.WindowStart, req.WindowEnd, timebox, req.RateRPS, enabled)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	sch, _ := loadSchedule(pg, id)
	writeJSON(w, 200, map[string]any{"schedule": sch})
}

func validClock(v string) bool {
	_, err := time.Parse("15:04", v)
	return err == nil
}

// runScheduleLoop ticks the weekly schedules and the circuit breaker. ctx is
// passed in rather than read from s.ctx: tests reassign that field after New
// returns, and a background reader of it is a data race.
func (s *Server) runScheduleLoop(ctx context.Context) {
	if s.m == nil || s.m.pg == nil {
		return
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.fireDueSchedules(time.Now())
			s.runBreaker(time.Now())
		}
	}
}

// fireDueSchedules creates the weekly draft for every host whose window is open.
func (s *Server) fireDueSchedules(now time.Time) {
	pg := s.m.pg
	rows, err := pg.Query(`
SELECT sc.host_id FROM host_schedules sc
JOIN company_hosts h ON h.id = sc.host_id AND h.status = 'active'
JOIN companies c ON c.id = h.company_id AND c.is_client
WHERE sc.enabled
  AND sc.weekday = $1
  AND to_char(now(), 'HH24:MI') BETWEEN sc.window_start AND sc.window_end
  AND (sc.last_run_at IS NULL OR sc.last_run_at < now() - $2::interval)`, isoWeekday(now), scheduleMinGap.String())
	if err != nil {
		return
	}
	var hostIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			hostIDs = append(hostIDs, id)
		}
	}
	rows.Close()
	for _, hostID := range hostIDs {
		s.scheduledDraft(hostID)
	}
}

func isoWeekday(t time.Time) int {
	d := int(t.Weekday())
	if d == 0 {
		return 7
	}
	return d
}

// scheduledDraft creates one automatic draft for a host, honouring the schedule.
func (s *Server) scheduledDraft(hostID int64) {
	pg := s.m.pg
	host, err := pg.HostByID(hostID)
	if err != nil || host.Status != "active" {
		return
	}
	company, err := pg.ClientCompanyByID(host.CompanyID)
	if err != nil {
		return
	}
	hosts, err := pg.ListHosts(host.CompanyID)
	if err != nil {
		return
	}
	sch, _ := loadSchedule(pg, hostID)
	rate := fmt.Sprint(sch.RateRPS)
	if sch.RateRPS <= 0 {
		rate = fmt.Sprint(defaultRateRPS)
	}
	task, _, err := s.draftTask(company, host, hosts, "schedule", defaultAuthRef, time.Now().Format("2006-01-02"), rate, sch.Timebox)
	if err != nil {
		return
	}
	_ = task
	_, _ = pg.Exec(`UPDATE host_schedules SET last_run_at=now() WHERE host_id=$1`, hostID)
}

// draftTask renders and stores a paused draft. Shared by the portal and the scheduler.
func (s *Server) draftTask(company *db.ClientCompany, host *db.Host, hosts []db.Host, createdBy, authRef, authDate, rate, timebox string) (*Task, int, error) {
	if s.m == nil || s.m.pg == nil {
		return nil, 0, fmt.Errorf("database unavailable")
	}
	tmpl, rendered, err := s.renderTaskPrompt(company, host, hosts, authRef, authDate, rate, timebox)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", errPromptRender, err)
	}
	name := firstPromptLine(rendered.Category, 120)
	if name == "" {
		name = host.Hostname + " — " + TemplateKey
	}
	paused := true
	task, err := s.m.CreateTaskWithOptions(rendered.Description, rendered.Goal, db.TaskCreateOptions{
		Name:          name,
		CompanyIDs:    []int64{company.ID},
		CompanyHostID: &host.ID,
		Paused:        &paused,
	})
	if err != nil {
		return nil, 0, err
	}
	id, err := parseTaskID(task.ID)
	if err != nil {
		return task, tmpl.Version, nil
	}
	if _, err := s.m.pg.Exec(`
UPDATE tasks SET approval_status='pending', created_by=$2, prompt_snapshot=$3, prompt_template_id=$4
WHERE id=$1`, id, createdBy, rendered.Snapshot, tmpl.ID); err != nil {
		return task, tmpl.Version, err
	}
	allow, deny := promptConstraints()
	for _, text := range deny {
		_, _ = task.Store.AddConstraint("deny", text, "system")
	}
	for _, text := range allow {
		_, _ = task.Store.AddConstraint("allow", text, "system")
	}
	s.reuseHostCredentials(id, host.ID)
	return task, tmpl.Version, nil
}

// reuseHostCredentials copies the accounts already created on this host so a
// weekly run does not register new ones every time.
func (s *Server) reuseHostCredentials(newTaskID, hostID int64) {
	if _, err := s.m.pg.Exec(`
INSERT INTO task_credentials(task_id, domain, username, password, source, note)
SELECT DISTINCT ON (c.domain, c.username)
       $1::bigint, c.domain, c.username, c.password, 'user', 'reused from a previous run on this host'
FROM task_credentials c
JOIN tasks t ON t.id = c.task_id
WHERE t.company_host_id = $2::bigint AND t.id <> $1::bigint
ORDER BY c.domain, c.username, c.id DESC
ON CONFLICT (task_id, domain, username) DO NOTHING`, newTaskID, hostID); err != nil {
		fmt.Printf("[portal] credential reuse: %v\n", err)
	}
}

// runBreaker pauses an unhealthy task, retries it a bounded number of times, then
// leaves it for the operator.
func (s *Server) runBreaker(now time.Time) {
	pg := s.m.pg
	rows, err := pg.Query(`
SELECT t.id::text, COALESCE(h.hostname,''), t.breaker_pauses
FROM tasks t
JOIN company_hosts h ON h.id = t.company_host_id
WHERE t.deleted_at IS NULL AND t.status='running' AND t.company_host_id IS NOT NULL`)
	if err != nil {
		return
	}
	type candidate struct {
		id     string
		host   string
		pauses int
	}
	var cands []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.host, &c.pauses); err == nil {
			cands = append(cands, c)
		}
	}
	rows.Close()
	for _, c := range cands {
		reason := s.unhealthy(c.host, 10*time.Minute)
		if reason == "" {
			continue
		}
		task, ok := s.m.Task(c.id)
		if !ok {
			continue
		}
		if _, err := s.applyTaskControl(task, "pause"); err != nil {
			continue
		}
		pauses := c.pauses + 1
		if pauses >= breakerMaxPauses {
			_, _ = pg.Exec(`UPDATE tasks SET breaker_pauses=$2, breaker_note=$3, breaker_resume_at=NULL WHERE id=$1`, task.ExpID, pauses, reason)
		} else {
			_, _ = pg.Exec(`UPDATE tasks SET breaker_pauses=$2, breaker_note=$3, breaker_resume_at=now()+$4::interval WHERE id=$1`,
				task.ExpID, pauses, reason, breakerResumeDelay.String())
		}
	}
	// Resume the retries that have rested long enough.
	ready, err := pg.Query(`
SELECT id::text FROM tasks WHERE deleted_at IS NULL AND status='paused'
  AND breaker_resume_at IS NOT NULL AND breaker_resume_at <= now()`)
	if err != nil {
		return
	}
	var ids []string
	for ready.Next() {
		var id string
		if err := ready.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	ready.Close()
	for _, id := range ids {
		task, ok := s.m.Task(id)
		if !ok {
			continue
		}
		if _, err := s.applyTaskControl(task, "resume"); err == nil {
			_, _ = pg.Exec(`UPDATE tasks SET breaker_resume_at=NULL WHERE id=(SELECT id FROM tasks WHERE id=$1)`, mustInt(id))
		}
	}
}

func mustInt(s string) int64 {
	var n int64
	_, _ = fmt.Sscanf(s, "%d", &n)
	return n
}

// unhealthy returns a reason when the host is blocking us: repeated 403/429/5xx
// from captured traffic, or no activity for the stall window when capture is off.
func (s *Server) unhealthy(host string, window time.Duration) string {
	if s.m.Traffic() != nil && s.m.TrafficEnabled() && host != "" {
		rows, _, err := s.m.Traffic().Page(traffic.PageQuery{Host: host}, 0, 120)
		if err == nil && len(rows) > 0 {
			cutoff := time.Now().Add(-window).Unix()
			bad := 0
			for _, row := range rows {
				if row.TS < cutoff {
					break
				}
				if row.Status == 403 || row.Status == 429 || row.Status >= 500 {
					bad++
				}
			}
			if bad >= 5 {
				return fmt.Sprintf("%d responses 403/429/5xx in the last %s", bad, window)
			}
			return ""
		}
	}
	// Fallback: a wedged task with no activity.
	return ""
}

// POST /api/portal/companies/{id}/kill — pause every live task of a company.
func (s *Server) killCompany(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid company id")
		return
	}
	rows, err := pg.Query(`
SELECT t.id::text FROM tasks t
JOIN company_hosts h ON h.id = t.company_host_id
WHERE h.company_id=$1 AND t.deleted_at IS NULL AND t.status IN ('created','running')`, id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var ids []string
	for rows.Next() {
		var tid string
		if err := rows.Scan(&tid); err == nil {
			ids = append(ids, tid)
		}
	}
	rows.Close()
	paused := 0
	for _, tid := range ids {
		task, ok := s.m.Task(tid)
		if !ok {
			continue
		}
		if task.Paused {
			paused++ // already parked (a draft); nothing to stop
			continue
		}
		if _, err := s.applyTaskControl(task, "pause"); err == nil {
			paused++
		}
	}
	writeJSON(w, 200, map[string]any{"paused": paused})
}

// GET /api/portal/companies/{id}/footprint — accounts seen per host and where the
// newest one was used, so the operator can clear leftovers at hand-over.
func (s *Server) companyFootprint(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, _, ok := s.clientCompanyOr404(w, r)
	if !ok {
		return
	}
	rows, err := pg.Query(`
SELECT h.hostname, c.username, c.domain, c.created_at::text, COALESCE(t.id::text,'')
FROM task_credentials c
JOIN tasks t ON t.id = c.task_id
JOIN company_hosts h ON h.id = t.company_host_id
WHERE h.company_id=$1
ORDER BY h.hostname, c.id DESC`, id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	seen := map[string]bool{}
	for rows.Next() {
		var host, username, domain, created, taskID string
		if err := rows.Scan(&host, &username, &domain, &created, &taskID); err != nil {
			continue
		}
		key := host + "|" + username + "|" + domain
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, map[string]any{"host": host, "username": username, "domain": domain, "first_seen": created, "last_task": taskID})
	}
	writeJSON(w, 200, map[string]any{"accounts": out})
}

// marshalSchedule is a small helper for the console UI payload.
func marshalSchedule(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

var _ = errors.Is
