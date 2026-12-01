package db

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Prompt templates: operator-owned doctrine, versioned per engagement key.
type PromptTemplate struct {
	ID         int64     `json:"id"`
	NKey       string    `json:"nkey"`
	Engagement string    `json:"engagement"`
	Version    int       `json:"version"`
	Body       string    `json:"body"`
	Active     bool      `json:"active"`
	UpdatedBy  string    `json:"updated_by"`
	CreatedAt  time.Time `json:"created_at"`
}

var (
	ErrTemplateNotFound = errors.New("prompt template not found")
	ErrTemplateInvalid  = errors.New("invalid prompt template")
)

// MaxTemplateBody bounds a template body (source markdown).
const MaxTemplateBody = 256 << 10

// CreateTemplateVersion stores a new version of nkey and activates it. Only one
// version per key stays active.
func (d *DB) CreateTemplateVersion(nkey, engagement, body, updatedBy string) (*PromptTemplate, error) {
	if nkey == "" {
		return nil, fmt.Errorf("%w: empty key", ErrTemplateInvalid)
	}
	if body == "" {
		return nil, fmt.Errorf("%w: empty body", ErrTemplateInvalid)
	}
	if len(body) > MaxTemplateBody {
		return nil, fmt.Errorf("%w: body too large", ErrTemplateInvalid)
	}
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var next int
	if err := tx.QueryRow(`SELECT COALESCE(max(version),0)+1 FROM prompt_templates WHERE nkey=$1`, nkey).Scan(&next); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE prompt_templates SET active=false WHERE nkey=$1 AND active`, nkey); err != nil {
		return nil, err
	}
	var t PromptTemplate
	err = tx.QueryRow(`
INSERT INTO prompt_templates(nkey, engagement, version, body, active, updated_by)
VALUES ($1,$2,$3,$4,true,$5)
RETURNING id, nkey, engagement, version, body, active, updated_by, created_at`,
		nkey, engagement, next, body, updatedBy).
		Scan(&t.ID, &t.NKey, &t.Engagement, &t.Version, &t.Body, &t.Active, &t.UpdatedBy, &t.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &t, tx.Commit()
}

// ActiveTemplate returns the active version of nkey.
func (d *DB) ActiveTemplate(nkey string) (*PromptTemplate, error) {
	var t PromptTemplate
	err := d.QueryRow(`
SELECT id, nkey, engagement, version, body, active, updated_by, created_at
FROM prompt_templates WHERE nkey=$1 AND active`, nkey).
		Scan(&t.ID, &t.NKey, &t.Engagement, &t.Version, &t.Body, &t.Active, &t.UpdatedBy, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTemplateNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// TemplateByID returns one template version.
func (d *DB) TemplateByID(id int64) (*PromptTemplate, error) {
	var t PromptTemplate
	err := d.QueryRow(`
SELECT id, nkey, engagement, version, body, active, updated_by, created_at
FROM prompt_templates WHERE id=$1`, id).
		Scan(&t.ID, &t.NKey, &t.Engagement, &t.Version, &t.Body, &t.Active, &t.UpdatedBy, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTemplateNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ListTemplates returns every template version, active first then newest.
func (d *DB) ListTemplates() ([]PromptTemplate, error) {
	rows, err := d.Query(`
SELECT id, nkey, engagement, version, body, active, updated_by, created_at
FROM prompt_templates ORDER BY active DESC, nkey, version DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PromptTemplate{}
	for rows.Next() {
		var t PromptTemplate
		if err := rows.Scan(&t.ID, &t.NKey, &t.Engagement, &t.Version, &t.Body, &t.Active, &t.UpdatedBy, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ActivateTemplateVersion makes one stored version active for its key.
func (d *DB) ActivateTemplateVersion(id int64) error {
	var nkey string
	if err := d.QueryRow(`SELECT nkey FROM prompt_templates WHERE id=$1`, id).Scan(&nkey); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTemplateNotFound
		}
		return err
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE prompt_templates SET active=false WHERE nkey=$1`, nkey); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE prompt_templates SET active=true WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit()
}
