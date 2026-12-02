package server

import (
	"errors"
	"io/fs"
	"net/http"
	"strings"

	"github.com/awvidianto/sentinel-precision/config"
	"github.com/awvidianto/sentinel-precision/db"
)

// Operator template management. Admin never reaches these routes (the allowlist
// does not list them), which is what keeps prompt shape under operator control.

// seedTemplates writes the shipped template on the first start that has none.
func (s *Server) seedTemplates() {
	if s.m == nil || s.m.pg == nil {
		return
	}
	pg := s.m.pg
	entries, err := fs.ReadDir(config.TemplateFS, "prompt-templates")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		key := strings.TrimSuffix(entry.Name(), ".md")
		if _, err := pg.ActiveTemplate(key); err == nil {
			continue
		}
		body, err := fs.ReadFile(config.TemplateFS, "prompt-templates/"+entry.Name())
		if err != nil {
			continue
		}
		_, _ = pg.CreateTemplateVersion(key, key, string(body), "seed")
	}
}

// GET /api/prompt-templates
func (s *Server) listTemplates(w http.ResponseWriter, _ *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	templates, err := pg.ListTemplates()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"templates": templates, "seed_key": TemplateKey})
}

// POST /api/prompt-templates — a new version, activated immediately.
func (s *Server) createTemplate(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, db.MaxTemplateBody+(8<<10))
	var req struct {
		NKey       string `json:"nkey"`
		Engagement string `json:"engagement"`
		Body       string `json:"body"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "invalid request format")
		return
	}
	key := strings.TrimSpace(req.NKey)
	if key == "" {
		key = TemplateKey
	}
	if _, _, _, err := promptSections(req.Body); err != nil {
		writeErr(w, 422, err.Error())
		return
	}
	// Validate the placeholders before storing: an unknown one would only fail at
	// draft time, when an admin is waiting.
	if unknown := unknownPlaceholders(req.Body); len(unknown) > 0 {
		writeErr(w, 422, "unknown placeholder(s): "+strings.Join(unknown, ", "))
		return
	}
	tmpl, err := pg.CreateTemplateVersion(key, strings.TrimSpace(req.Engagement), req.Body, actorFrom(r).Username)
	if err != nil {
		if errors.Is(err, db.ErrTemplateInvalid) {
			writeErr(w, 400, err.Error())
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, tmpl)
}

// POST /api/prompt-templates/{id}/activate
func (s *Server) activateTemplate(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid template id")
		return
	}
	if err := pg.ActivateTemplateVersion(id); err != nil {
		if errors.Is(err, db.ErrTemplateNotFound) {
			writeErr(w, 404, "template not found")
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// knownPlaceholders is the renderer's vocabulary.
var knownPlaceholders = map[string]bool{
	"company_name": true, "industry": true, "region": true, "scale": true,
	"host": true, "sibling_hosts": true, "auth_ref": true, "auth_date": true,
	"rate": true, "timebox": true, "month": true, "business_context": true,
}

func unknownPlaceholders(body string) []string {
	var out []string
	for _, m := range placeholderRE.FindAllStringSubmatch(body, -1) {
		if !knownPlaceholders[m[1]] {
			out = append(out, m[1])
		}
	}
	return out
}
