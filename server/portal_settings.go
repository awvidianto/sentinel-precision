package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Portal settings the operator owns: which LLM profile writes the business-context
// sentence of a prompt. It is deliberately separate from the pentest execution
// profile, so swapping the cheap prompt model never touches a running task.

// GET /api/portal/settings
func (s *Server) getPortalSettings(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	raw, _, _ := pg.GetSetting(promptSettingsKey)
	profileID, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	var profileName, model string
	if profileID > 0 {
		_ = pg.QueryRow(`SELECT name, model FROM llm_profiles WHERE id=$1`, profileID).Scan(&profileName, &model)
	}
	writeJSON(w, 200, map[string]any{
		"prompt_profile_id":    profileID,
		"prompt_profile_name":  profileName,
		"prompt_profile_model": model,
		"template_key":         TemplateKey,
	})
}

// PUT /api/portal/settings
func (s *Server) setPortalSettings(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var req struct {
		PromptProfileID int64 `json:"prompt_profile_id"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "invalid request format")
		return
	}
	if req.PromptProfileID < 0 {
		writeErr(w, 400, "prompt_profile_id must be positive or 0 to clear")
		return
	}
	if req.PromptProfileID > 0 {
		var exists int
		if err := pg.QueryRow(`SELECT count(*) FROM llm_profiles WHERE id=$1`, req.PromptProfileID).Scan(&exists); err != nil || exists == 0 {
			writeErr(w, 400, fmt.Sprintf("LLM profile %d does not exist", req.PromptProfileID))
			return
		}
	}
	if err := pg.SetSetting(promptSettingsKey, strconv.FormatInt(req.PromptProfileID, 10)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "prompt_profile_id": req.PromptProfileID})
}
