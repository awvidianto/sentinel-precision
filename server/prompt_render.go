package server

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/awvidianto/sentinel-precision/db"
)

// Prompt rendering.
//
// The template is doctrine, not something the model rewrites: every placeholder is
// filled deterministically from the company/host rows, and the optional LLM call
// only produces the business-context sentence. A prompt that still contains a
// placeholder, or that names a host outside the inventory, is refused before a
// task is created.

// TemplateKey is the engagement key of the seeded web-application template.
const TemplateKey = "pentest-web-host"

// promptSettingsKey holds the LLM profile used for prompt generation.
const promptSettingsKey = "portal.prompt_profile_id"

// Defaults applied when the operator has not set them on the host schedule yet.
const (
	defaultRateRPS = 10
	defaultTimebox = "1 sesi"
	defaultAuthRef = "surat otorisasi tertulis"
)

var placeholderRE = regexp.MustCompile(`\{\{\s*([a-z_]+)\s*\}\}`)

// promptSections splits a template body into its three required headings.
func promptSections(body string) (category, description, goal string, err error) {
	find := func(name string) (start, end int) {
		marker := "## " + name
		idx := strings.Index(body, marker)
		if idx < 0 {
			return -1, -1
		}
		return idx + len(marker), -1
	}
	catStart, _ := find("Task category")
	descStart, _ := find("Description")
	goalStart, _ := find("Goal")
	if catStart < 0 || descStart < 0 || goalStart < 0 {
		return "", "", "", fmt.Errorf("template must contain the \"## Task category\", \"## Description\" and \"## Goal\" sections")
	}
	if !(catStart < descStart && descStart < goalStart) {
		return "", "", "", fmt.Errorf("template sections are out of order (category, description, goal)")
	}
	return strings.TrimSpace(body[catStart:descStart]), strings.TrimSpace(body[descStart:goalStart]), strings.TrimSpace(body[goalStart:]), nil
}

// renderPromptVars substitutes every {{placeholder}} in one section.
func renderPromptVars(section string, vars map[string]string) (string, error) {
	var missing []string
	out := placeholderRE.ReplaceAllStringFunc(section, func(m string) string {
		key := placeholderRE.FindStringSubmatch(m)[1]
		value, ok := vars[key]
		if !ok {
			missing = append(missing, key)
			return m
		}
		return value
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("unknown placeholder(s): %s", strings.Join(missing, ", "))
	}
	if placeholderRE.MatchString(out) {
		return "", fmt.Errorf("unrendered placeholder left in the prompt")
	}
	return out, nil
}

// promptVars builds the deterministic substitution map for one host.
func promptVars(company *db.ClientCompany, host *db.Host, siblings []string, authRef, authDate, rate, timebox, businessContext string) map[string]string {
	industry := strings.TrimSpace(company.Industry)
	if industry == "" {
		industry = "bisnis umum"
	}
	region := strings.TrimSpace(company.Region)
	if region == "" {
		region = "Indonesia"
	}
	scale := strings.TrimSpace(company.Scale)
	if scale == "" {
		scale = "skala tidak disebutkan"
	}
	sib := strings.Join(siblings, ", ")
	if sib == "" {
		sib = "tidak ada"
	}
	return map[string]string{
		"company_name":     company.Name,
		"industry":         industry,
		"region":           region,
		"scale":            scale,
		"host":             host.Hostname,
		"sibling_hosts":    sib,
		"auth_ref":         authRef,
		"auth_date":        authDate,
		"rate":             rate,
		"timebox":          timebox,
		"month":            time.Now().Format("2006-01"),
		"business_context": businessContext,
	}
}

// renderedPrompt is what a draft stores: the three fields plus the full snapshot.
type renderedPrompt struct {
	Category    string
	Description string
	Goal        string
	Snapshot    string
}

func (p renderedPrompt) snapshot() string {
	return "## Task category\n\n" + p.Category + "\n\n## Description\n\n" + p.Description + "\n\n## Goal\n\n" + p.Goal + "\n"
}

// fallbackContext is the deterministic business-context sentence used when no
// prompt model is configured or the call fails.
func fallbackContext(company *db.ClientCompany, host *db.Host) string {
	return fmt.Sprintf("%s bergerak di %s, pasar %s, skala %s. Fokus uji host %s sebagai permukaan utama.",
		company.Name, orDefault(company.Industry, "bisnis umum"), orDefault(company.Region, "Indonesia"),
		orDefault(company.Scale, "tidak disebutkan"), host.Hostname)
}

func orDefault(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// promptModelID returns the configured prompt-generation profile, 0 when unset.
func (s *Server) promptModelID() int64 {
	if s.m == nil || s.m.pg == nil {
		return 0
	}
	raw, ok, err := s.m.pg.GetSetting(promptSettingsKey)
	if err != nil || !ok {
		return 0
	}
	var id int64
	if _, err := fmt.Sscanf(raw, "%d", &id); err != nil {
		return 0
	}
	return id
}

// generateBusinessContext asks the prompt model for one or two sentences of
// business context. Any failure falls back to the deterministic sentence.
func (s *Server) generateBusinessContext(company *db.ClientCompany, host *db.Host) string {
	fallback := fallbackContext(company, host)
	profileID := s.promptModelID()
	if profileID == 0 {
		return fallback
	}
	prov, _, ok := s.providerForProfile(profileID)
	if !ok {
		return fallback
	}
	system := strings.Join([]string{
		"Kamu menulis SATU kalimat konteks bisnis untuk prompt pentest.",
		"Masukan: data perusahaan dan satu host. Keluaran: satu atau dua kalimat bahasa Indonesia,",
		"tanpa bullet, tanpa markdown, maksimal 220 karakter, menyebut industri/region/skala dan",
		"permukaan yang diuji. Jangan mengarang stack atau teknologi yang tidak disebutkan.",
	}, " ")
	user := fmt.Sprintf("Perusahaan: %s\nIndustri: %s\nRegion: %s\nSkala: %s\nHost: %s",
		company.Name, orDefault(company.Industry, "-"), orDefault(company.Region, "-"),
		orDefault(company.Scale, "-"), host.Hostname)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	text, err := streamCollectText(ctx, prov, system, user, 400)
	if err != nil {
		return fallback
	}
	text = strings.TrimSpace(text)
	text = strings.Trim(text, "\"")
	if text == "" || len(text) > 400 {
		return fallback
	}
	return strings.ReplaceAll(text, "\n", " ")
}

// renderTaskPrompt renders the active template for one host and validates that no
// target outside the inventory leaked into the prompt.
func (s *Server) renderTaskPrompt(company *db.ClientCompany, host *db.Host, allHosts []db.Host, authRef, authDate, rate, timebox string) (*db.PromptTemplate, *renderedPrompt, error) {
	if s.m == nil || s.m.pg == nil {
		return nil, nil, fmt.Errorf("database unavailable")
	}
	tmpl, err := s.m.pg.ActiveTemplate(TemplateKey)
	if errors.Is(err, db.ErrTemplateNotFound) {
		return nil, nil, fmt.Errorf("no active prompt template; seed one first")
	}
	if err != nil {
		return nil, nil, err
	}
	category, description, goal, err := promptSections(tmpl.Body)
	if err != nil {
		return nil, nil, err
	}
	var siblings []string
	for _, h := range allHosts {
		if h.Status == "active" && h.Hostname != host.Hostname {
			siblings = append(siblings, h.Hostname)
		}
	}
	vars := promptVars(company, host, siblings, authRef, authDate, rate, timebox, s.generateBusinessContext(company, host))

	rendered := &renderedPrompt{}
	if rendered.Category, err = renderPromptVars(category, vars); err != nil {
		return nil, nil, err
	}
	if rendered.Description, err = renderPromptVars(description, vars); err != nil {
		return nil, nil, err
	}
	if rendered.Goal, err = renderPromptVars(goal, vars); err != nil {
		return nil, nil, err
	}
	// The doctrine says out-of-scope hosts are only flagged, but a prompt naming
	// one as a target is worth catching before it runs.
	if err := s.checkPromptHosts(rendered, allHosts); err != nil {
		return nil, nil, err
	}
	rendered.Snapshot = rendered.snapshot()
	return tmpl, rendered, nil
}

// checkPromptHosts refuses a prompt that names an unknown, in-stock-looking host.
func (s *Server) checkPromptHosts(p *renderedPrompt, hosts []db.Host) error {
	known := map[string]bool{}
	for _, h := range hosts {
		known[h.Hostname] = true
	}
	// Only the deterministic host slots are checked: free text may legitimately
	// discuss sibling domains. The renderer already guarantees {{host}} and
	// {{sibling_hosts}} came from the inventory, so this guards template edits that
	// hard-code a host.
	for line := range strings.SplitSeq(p.Description, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "- https://") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "- https://"))
		if len(fields) == 0 {
			continue
		}
		candidate := strings.TrimSuffix(fields[0], "/")
		if candidate == "" || strings.Contains(candidate, "[") {
			continue
		}
		if !known[candidate] {
			return fmt.Errorf("prompt names %q, which is not in the host inventory", candidate)
		}
	}
	return nil
}

// promptConstraints returns the deny/allow set derived from the doctrine. It is
// seeded into task_constraints, the highest-priority block of the system prompt.
func promptConstraints() (allow, deny []string) {
	allow = []string{
		"GET/HEAD/OPTIONS dan observasi non-mutasi ke host in-scope",
		"registrasi maksimal 2 akun milik tester pada host in-scope",
		"login, verifikasi email, dan reset password pada akun tester sendiri",
		"ubah/hapus profil akun tester sendiri",
		"unggah satu file kecil ke field milik akun sendiri lalu hapus",
		"batalkan order milik sendiri",
	}
	deny = []string{
		"request ke host di luar daftar in-scope (flag saja, jangan dites)",
		"konten publik, komentar/review pada thread orang lain",
		"mengubah atau menghapus data milik pihak ketiga",
		"memicu email/SMS/push ke user nyata",
		"transaksi berbayar / pembayaran nyata",
		"operasi bulk dan upload massal",
		"SQL write: UPDATE/DELETE/DROP/stacked-write",
		"load test / DoS",
	}
	return allow, deny
}
