package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/awvidianto/sentinel-precision/db"
)

// Portal task drafts and the operator approval gate.
//
// A draft is created paused, so the engine cannot pick it up. Approval resumes it;
// rejection keeps it parked with a reason. Both decisions record who decided.

// GET /api/portal/tasks — admin view: drafts and runs with the approval state.
func (s *Server) listPortalTasks(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	rows, err := pg.Query(`
SELECT t.id::text, COALESCE(t.name,''), t.status, t.approval_status, COALESCE(t.rejected_reason,''),
       COALESCE(h.hostname,''), COALESCE(c.name,''), t.created_at::text
FROM tasks t
LEFT JOIN company_hosts h ON h.id = t.company_host_id
LEFT JOIN companies c ON c.id = h.company_id
WHERE t.deleted_at IS NULL AND t.company_host_id IS NOT NULL
ORDER BY t.created_at DESC
LIMIT 200`)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, status, approval, reason, hostname, company, created string
		if err := rows.Scan(&id, &name, &status, &approval, &reason, &hostname, &company, &created); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		out = append(out, map[string]any{
			"id": id, "name": name, "status": status, "approval_status": approval,
			"rejected_reason": reason, "hostname": hostname, "company_name": company, "created_at": created,
		})
	}
	writeJSON(w, 200, map[string]any{"tasks": out, "rows": rows.Err() == nil})
}

// GET /api/portal/tasks/{id} — one draft/run with its host and approval state.
func (s *Server) getPortalTask(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid task id")
		return
	}
	var name, status, approval, reason, hostname, company, createdBy, approvedBy, snapshot, created string
	var approvedAt *time.Time
	err := pg.QueryRow(`
SELECT COALESCE(t.name,''), t.status, t.approval_status, COALESCE(t.rejected_reason,''),
       COALESCE(h.hostname,''), COALESCE(c.name,''), COALESCE(t.created_by,''),
       COALESCE(t.approved_by,''), t.approved_at, t.created_at::text, COALESCE(t.prompt_snapshot,'')
FROM tasks t
LEFT JOIN company_hosts h ON h.id = t.company_host_id
LEFT JOIN companies c ON c.id = h.company_id
WHERE t.id=$1 AND t.deleted_at IS NULL`, id).
		Scan(&name, &status, &approval, &reason, &hostname, &company, &createdBy, &approvedBy, &approvedAt, &created, &snapshot)
	if err != nil {
		writeErr(w, 404, "task not found")
		return
	}
	out := map[string]any{
		"id": fmt.Sprint(id), "name": name, "status": status, "approval_status": approval,
		"rejected_reason": reason, "hostname": hostname, "company_name": company,
		"created_by": createdBy, "approved_by": approvedBy, "created_at": created,
	}
	if approvedAt != nil {
		out["approved_at"] = approvedAt.Format(time.RFC3339)
	}
	// The prompt itself is operator-only; the portal shows the summary fields.
	if actorFrom(r).IsOperator() {
		out["prompt_snapshot"] = snapshot
	}
	writeJSON(w, 200, out)
}

// POST /api/portal/tasks — render a draft for one host of a client company.
func (s *Server) createPortalTask(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var req struct {
		HostID   int64  `json:"host_id"`
		AuthRef  string `json:"auth_ref"`
		AuthDate string `json:"auth_date"`
		Rate     string `json:"rate"`
		Timebox  string `json:"timebox"`
	}
	if err := decode(w, r, &req); err != nil || req.HostID <= 0 {
		writeErr(w, 400, "host_id is required")
		return
	}
	host, err := pg.HostByID(req.HostID)
	if errors.Is(err, db.ErrHostNotFound) {
		writeErr(w, 404, "host not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if host.Status != "active" {
		writeErr(w, 400, "host is retired")
		return
	}
	company, err := pg.ClientCompanyByID(host.CompanyID)
	if errors.Is(err, db.ErrCompanyNotClient) {
		writeErr(w, 400, "company is not marked as a client")
		return
	}
	if err != nil {
		writeErr(w, 404, "company not found")
		return
	}
	hosts, err := pg.ListHosts(host.CompanyID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	rate := strings.TrimSpace(req.Rate)
	if rate == "" {
		rate = fmt.Sprint(defaultRateRPS)
	}
	timebox := strings.TrimSpace(req.Timebox)
	if timebox == "" {
		timebox = defaultTimebox
	}
	authRef := strings.TrimSpace(req.AuthRef)
	if authRef == "" {
		authRef = defaultAuthRef
	}
	authDate := strings.TrimSpace(req.AuthDate)
	if authDate == "" {
		authDate = time.Now().Format("2006-01-02")
	}

	task, templateVersion, err := s.draftTask(company, host, hosts, actorFrom(r).Username, authRef, authDate, rate, timebox)
	if err != nil {
		if errors.Is(err, errPromptRender) {
			writeErr(w, 422, err.Error())
			return
		}
		if strings.Contains(err.Error(), "uq_tasks_live_host") {
			writeErr(w, 409, "this host already has a live task")
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{
		"id": task.ID, "hostname": host.Hostname, "name": task.Name,
		"approval_status": "pending", "template_version": templateVersion,
	})
}

func firstPromptLine(s string, max int) string {
	s = strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	if len(s) > max {
		s = s[:max]
	}
	return s
}

// POST /api/tasks/{id}/approval — operator decision.
func (s *Server) decideTaskApproval(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "invalid request format")
		return
	}
	switch req.Decision {
	case "approve", "reject":
	default:
		writeErr(w, 400, "decision must be approve|reject")
		return
	}
	taskID, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid task id")
		return
	}
	if req.Decision == "approve" {
		if err := s.approveTask(taskID, actorFrom(r).Username); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"approval_status": "approved"})
		return
	}
	res, err := pg.Exec(`
UPDATE tasks SET approval_status='rejected', rejected_reason=$2, approved_by=$3, approved_at=NULL, paused=true
WHERE id=$1 AND deleted_at IS NULL AND approval_status IN ('pending','approved')`, taskID, strings.TrimSpace(req.Reason), actorFrom(r).Username)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, 409, "task is not awaiting approval")
		return
	}
	writeJSON(w, 200, map[string]any{"approval_status": "rejected"})
}

// approveTask flips the approval flag and resumes the task.
func (s *Server) approveTask(taskID int64, approver string) error {
	pg := s.m.pg
	res, err := pg.Exec(`
UPDATE tasks SET approval_status='approved', approved_by=$2, approved_at=now(), rejected_reason=''
WHERE id=$1 AND deleted_at IS NULL AND approval_status IN ('pending','rejected')`, taskID, approver)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("task is not awaiting approval")
	}
	t, ok := s.m.Task(fmt.Sprint(taskID))
	if !ok {
		return nil
	}
	if _, err := s.applyTaskControl(t, "resume"); err != nil {
		return nil // approved but not yet resumable (e.g. still starting); the operator can resume
	}
	return nil
}

// POST /api/portal/tasks/approve-batch {company_id} — approve every pending draft
// of one company in one call.
func (s *Server) approveTasksBatch(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req struct {
		CompanyID int64 `json:"company_id"`
	}
	if err := decode(w, r, &req); err != nil || req.CompanyID <= 0 {
		writeErr(w, 400, "company_id is required")
		return
	}
	rows, err := pg.Query(`
SELECT t.id FROM tasks t
JOIN company_hosts h ON h.id = t.company_host_id
WHERE h.company_id=$1 AND t.deleted_at IS NULL AND t.approval_status='pending'
ORDER BY t.id`, req.CompanyID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			writeErr(w, 500, err.Error())
			return
		}
		ids = append(ids, id)
	}
	rows.Close()

	approved, failed := 0, 0
	for _, id := range ids {
		if err := s.approveTask(id, actorFrom(r).Username); err != nil {
			failed++
			continue
		}
		approved++
	}
	writeJSON(w, 200, map[string]any{"approved": approved, "failed": failed, "total": len(ids)})
}

// approvalBlocksRun reports whether the resume attempt must wait for a decision.
func approvalBlocksRun(pg *db.DB, taskID string) (string, bool) {
	var status string
	id, err := parseTaskID(taskID)
	if err != nil {
		return "", false
	}
	if err := pg.QueryRow(`SELECT approval_status FROM tasks WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&status); err != nil {
		return "", false
	}
	if status == "pending" || status == "rejected" {
		return status, true
	}
	return status, false
}
