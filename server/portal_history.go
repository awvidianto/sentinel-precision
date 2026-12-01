package server

import (
	"net/http"
)

// Task history per host: one row per run with its approval state and finding
// counts, so a weekly series and its deltas are visible without opening tasks.
//
// GET /api/hosts/{id}/history
func (s *Server) hostHistory(w http.ResponseWriter, r *http.Request) {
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
	rows, err := pg.Query(`
SELECT t.id::text, t.status, t.approval_status, t.created_at::text, COALESCE(t.completed_at::text,''),
       (SELECT count(*) FROM exploration_nodes n WHERE n.exploration_id=t.exploration_id AND n.kind='finding'
          AND COALESCE(n.delete_reason,'')=''),
       COALESCE(t.breaker_note,'')
FROM tasks t
WHERE t.company_host_id=$1 AND t.deleted_at IS NULL
ORDER BY t.created_at DESC
LIMIT 60`, id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var taskID, status, approval, created, completed, note string
		var findings int
		if err := rows.Scan(&taskID, &status, &approval, &created, &completed, &findings, &note); err != nil {
			continue
		}
		out = append(out, map[string]any{
			"id": taskID, "status": status, "approval_status": approval,
			"created_at": created, "completed_at": completed, "findings": findings, "breaker_note": note,
		})
	}
	writeJSON(w, 200, map[string]any{"host": host.Hostname, "runs": out})
}
