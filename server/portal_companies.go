package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/awvidianto/sentinel-precision/db"
)

// Portal company + host endpoints.
//
// Visibility rule: an admin may only touch companies flagged is_client. The
// guards run here, in the handlers, because the allowlist (roles.go) decides
// which endpoints an admin reaches, not which rows.

const maxHostRequestBytes = 8 << 10

// clientCompanyOr404 resolves the path id and enforces the client flag for the
// admin role. The operator may inspect any company through the console, so it
// only gets the row.
func (s *Server) clientCompanyOr404(w http.ResponseWriter, r *http.Request) (int64, *db.ClientCompany, bool) {
	pg := s.pg(w)
	if pg == nil {
		return 0, nil, false
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid company id")
		return 0, nil, false
	}
	company, err := pg.ClientCompanyByID(id)
	if errors.Is(err, db.ErrCompanyNotFound) {
		writeErr(w, 404, "company not found")
		return 0, nil, false
	}
	if errors.Is(err, db.ErrCompanyNotClient) {
		if actorFrom(r).IsOperator() {
			// The operator can still work on an unmarked company: report it as a
			// client view with empty portal fields.
			return id, &db.ClientCompany{ID: id}, true
		}
		writeErr(w, 404, "company not found")
		return 0, nil, false
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return 0, nil, false
	}
	return id, company, true
}

// GET /api/companies/{id}/hosts
func (s *Server) listCompanyHosts(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, _, ok := s.clientCompanyOr404(w, r)
	if !ok {
		return
	}
	hosts, err := pg.ListHosts(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	month := db.MonthKey(time.Now())
	used, err := pg.CountHostsForMonth(id, month)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"hosts":      hosts,
		"month":      month,
		"used":       used,
		"quota":      db.HostQuotaPerMonth,
		"over_quota": used > db.HostQuotaPerMonth,
	})
}

// POST /api/companies/{id}/hosts
func (s *Server) createCompanyHost(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, _, ok := s.clientCompanyOr404(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxHostRequestBytes)
	var req struct {
		Hostname string `json:"hostname"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "invalid request format")
		return
	}
	if strings.TrimSpace(req.Hostname) == "" {
		writeErr(w, 400, "hostname required")
		return
	}
	month := db.MonthKey(time.Now())
	host, used, err := pg.CreateHost(id, req.Hostname, month, actorFrom(r).Username)
	switch {
	case errors.Is(err, db.ErrHostInvalid):
		writeErr(w, 400, err.Error())
		return
	case errors.Is(err, db.ErrHostTaken):
		writeErr(w, 409, "host is already active for this company")
		return
	case errors.Is(err, db.ErrCompanyNotClient):
		writeErr(w, 400, "company is not marked as a client")
		return
	case errors.Is(err, db.ErrCompanyNotFound):
		writeErr(w, 404, "company not found")
		return
	case err != nil:
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{
		"host":       host,
		"used":       used,
		"quota":      db.HostQuotaPerMonth,
		"over_quota": used > db.HostQuotaPerMonth,
	})
}

// DELETE /api/hosts/{id} — retire, keeping the month history.
func (s *Server) retireHost(w http.ResponseWriter, r *http.Request) {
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
	if errors.Is(err, db.ErrHostNotFound) {
		writeErr(w, 404, "host not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !actorFrom(r).IsOperator() {
		if _, err := pg.ClientCompanyByID(host.CompanyID); err != nil {
			writeErr(w, 404, "host not found")
			return
		}
	}
	if err := pg.RetireHost(id); err != nil {
		if errors.Is(err, db.ErrHostNotFound) {
			writeErr(w, 404, "host not found")
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"retired": true})
}

// PATCH /api/companies/{id}/profile
func (s *Server) updateCompanyProfile(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, _, ok := s.clientCompanyOr404(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUserRequestBytes)
	var req struct {
		Industry string `json:"industry"`
		Region   string `json:"region"`
		Scale    string `json:"scale"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "invalid request format")
		return
	}
	if err := pg.SetCompanyProfile(id, req.Industry, req.Region, req.Scale); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	company, err := pg.ClientCompanyByID(id)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	writeJSON(w, 200, company)
}

// POST /api/companies/{id}/client — operator marks or unmarks a client.
func (s *Server) setCompanyClient(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid company id")
		return
	}
	var req struct {
		IsClient *bool `json:"is_client"`
	}
	if err := decode(w, r, &req); err != nil || req.IsClient == nil {
		writeErr(w, 400, "is_client is required")
		return
	}
	if err := pg.SetCompanyClient(id, *req.IsClient); err != nil {
		if errors.Is(err, db.ErrCompanyNotFound) {
			writeErr(w, 404, "company not found")
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "is_client": *req.IsClient})
}

// GET /api/portal/companies — the admin's company list (clients only).
func (s *Server) listPortalCompanies(w http.ResponseWriter, _ *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	companies, err := pg.ListClientCompanies()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"companies": companies, "quota": db.HostQuotaPerMonth})
}
