package db

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Portal host inventory and client fields.
//
// One host is one task: the portal never expands a wildcard, so every host the
// operator runs against was typed by a human. The monthly quota is soft (see
// HostQuotaPerMonth): exceeding it returns a warning, not an error.

// HostQuotaPerMonth is the documented allowance per client company per month.
const HostQuotaPerMonth = 5

var (
	ErrHostInvalid      = fmt.Errorf("invalid host")
	ErrHostTaken        = errors.New("host already active for this company")
	ErrHostNotFound     = errors.New("host not found")
	ErrCompanyNotClient = errors.New("company is not a client")
)

var hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// NormalizeHost trims, lowercases and strips a scheme, trailing slash and port.
func NormalizeHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	for _, prefix := range []string{"https://", "http://"} {
		h = strings.TrimPrefix(h, prefix)
	}
	h = strings.TrimSuffix(h, "/")
	// Drop a port (host:443), but keep IPv6-ish input intact.
	if i := strings.LastIndex(h, ":"); i > 0 && strings.Count(h, ":") == 1 {
		h = h[:i]
	}
	return h
}

// ValidHost reports whether h is a usable single hostname.
func ValidHost(h string) error {
	if h == "" {
		return fmt.Errorf("%w: empty host", ErrHostInvalid)
	}
	if strings.Contains(h, "*") {
		return fmt.Errorf("%w: wildcards are not accepted", ErrHostInvalid)
	}
	if len(h) > 253 {
		return fmt.Errorf("%w: host too long", ErrHostInvalid)
	}
	if !hostRE.MatchString(h) {
		return fmt.Errorf("%w: %q is not a valid hostname", ErrHostInvalid, h)
	}
	return nil
}

// Host is one row of a company's host inventory.
type Host struct {
	ID        int64      `json:"id"`
	CompanyID int64      `json:"company_id"`
	Hostname  string     `json:"hostname"`
	Status    string     `json:"status"`
	MonthKey  string     `json:"month_key"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	RetiredAt *time.Time `json:"retired_at,omitempty"`
}

const hostCols = `id, company_id, hostname, status, month_key, created_by, created_at, retired_at`

// MonthKey formats a time as the quota's YYYY-MM bucket.
func MonthKey(t time.Time) string { return t.Format("2006-01") }

// ListHosts returns a company's hosts, active first then newest.
func (d *DB) ListHosts(companyID int64) ([]Host, error) {
	rows, err := d.Query(`SELECT `+hostCols+` FROM company_hosts WHERE company_id=$1
ORDER BY (status='retired'), created_at DESC, id DESC`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Host{}
	for rows.Next() {
		var h Host
		if err := rows.Scan(&h.ID, &h.CompanyID, &h.Hostname, &h.Status, &h.MonthKey, &h.CreatedBy, &h.CreatedAt, &h.RetiredAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// HostByID returns one host row.
func (d *DB) HostByID(id int64) (*Host, error) {
	var h Host
	err := d.QueryRow(`SELECT `+hostCols+` FROM company_hosts WHERE id=$1`, id).
		Scan(&h.ID, &h.CompanyID, &h.Hostname, &h.Status, &h.MonthKey, &h.CreatedBy, &h.CreatedAt, &h.RetiredAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrHostNotFound
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

// CountHostsForMonth returns how many hosts were added to the company in month
// (any status, so retiring does not free a slot within the same month).
func (d *DB) CountHostsForMonth(companyID int64, month string) (int, error) {
	var n int
	err := d.QueryRow(`SELECT count(*) FROM company_hosts WHERE company_id=$1 AND month_key=$2`, companyID, month).Scan(&n)
	return n, err
}

// CreateHost adds a host to a client company. usedAfter is the month's count after
// the insert, so the caller can warn past the quota without blocking.
func (d *DB) CreateHost(companyID int64, rawHost, month, createdBy string) (host *Host, usedAfter int, err error) {
	hostname := NormalizeHost(rawHost)
	if err := ValidHost(hostname); err != nil {
		return nil, 0, err
	}
	var isClient bool
	if err := d.QueryRow(`SELECT is_client FROM companies WHERE id=$1`, companyID).Scan(&isClient); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, ErrCompanyNotFound
		}
		return nil, 0, err
	}
	if !isClient {
		return nil, 0, ErrCompanyNotClient
	}
	var h Host
	err = d.QueryRow(`
INSERT INTO company_hosts(company_id, hostname, month_key, created_by)
VALUES ($1,$2,$3,$4)
RETURNING `+hostCols, companyID, hostname, month, createdBy).
		Scan(&h.ID, &h.CompanyID, &h.Hostname, &h.Status, &h.MonthKey, &h.CreatedBy, &h.CreatedAt, &h.RetiredAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, 0, ErrHostTaken
		}
		return nil, 0, err
	}
	used, err := d.CountHostsForMonth(companyID, month)
	if err != nil {
		return &h, 0, nil
	}
	return &h, used, nil
}

// RetireHost marks a host retired; the row is kept for the monthly history.
func (d *DB) RetireHost(id int64) error {
	res, err := d.Exec(`UPDATE company_hosts SET status='retired', retired_at=now() WHERE id=$1 AND status='active'`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrHostNotFound
	}
	return nil
}

// SetCompanyProfile stores the fields the prompt template needs.
func (d *DB) SetCompanyProfile(id int64, industry, region, scale string) error {
	res, err := d.Exec(`UPDATE companies SET industry=$2, region=$3, scale=$4 WHERE id=$1`,
		id, strings.TrimSpace(industry), strings.TrimSpace(region), strings.TrimSpace(scale))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrCompanyNotFound
	}
	return nil
}

// SetCompanyClient marks or unmarks a company as a portal client.
func (d *DB) SetCompanyClient(id int64, isClient bool) error {
	res, err := d.Exec(`UPDATE companies SET is_client=$2 WHERE id=$1`, id, isClient)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrCompanyNotFound
	}
	return nil
}

// ClientCompany is a portal-visible company with its active host count.
type ClientCompany struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Industry     string `json:"industry"`
	Region       string `json:"region"`
	Scale        string `json:"scale"`
	PortalStatus string `json:"portal_status"`
	HostsActive  int    `json:"hosts_active"`
	CreatedAt    string `json:"created_at"`
}

const clientCompanyCols = `c.id, c.name, c.industry, c.region, c.scale, c.portal_status,
       count(h.id) FILTER (WHERE h.status='active'), c.created_at::text`

// ListClientCompanies returns only client companies, with the active host count.
func (d *DB) ListClientCompanies() ([]ClientCompany, error) {
	rows, err := d.Query(`SELECT ` + clientCompanyCols + `
FROM companies c
LEFT JOIN company_hosts h ON h.company_id = c.id
WHERE c.is_client
GROUP BY c.id
ORDER BY c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClientCompany{}
	for rows.Next() {
		var c ClientCompany
		if err := rows.Scan(&c.ID, &c.Name, &c.Industry, &c.Region, &c.Scale, &c.PortalStatus, &c.HostsActive, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ClientCompanyByID returns one client company. A non-client company yields
// ErrCompanyNotClient so the portal cannot reach console-only rows.
func (d *DB) ClientCompanyByID(id int64) (*ClientCompany, error) {
	var c ClientCompany
	var isClient bool
	err := d.QueryRow(`SELECT `+clientCompanyCols+`, c.is_client
FROM companies c
LEFT JOIN company_hosts h ON h.company_id = c.id
WHERE c.id=$1
GROUP BY c.id`, id).
		Scan(&c.ID, &c.Name, &c.Industry, &c.Region, &c.Scale, &c.PortalStatus, &c.HostsActive, &c.CreatedAt, &isClient)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCompanyNotFound
	}
	if err != nil {
		return nil, err
	}
	if !isClient {
		return nil, ErrCompanyNotClient
	}
	return &c, nil
}
