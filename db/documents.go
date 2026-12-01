package db

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// CompanyDocument is one uploaded legal document (metadata only; the bytes live
// on disk under the doc directory).
type CompanyDocument struct {
	ID          int64      `json:"id"`
	CompanyID   int64      `json:"company_id"`
	Kind        string     `json:"kind"`
	Filename    string     `json:"filename"`
	StoredName  string     `json:"-"`
	ContentType string     `json:"content_type"`
	SizeBytes   int64      `json:"size_bytes"`
	Status      string     `json:"status"`
	Note        string     `json:"note"`
	UploadedBy  string     `json:"uploaded_by"`
	UploadedAt  time.Time  `json:"uploaded_at"`
	ReviewedBy  string     `json:"reviewed_by"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
}

var (
	ErrDocumentNotFound  = errors.New("document not found")
	ErrDocumentKind      = errors.New("unknown document kind")
	ErrDocumentStatus    = errors.New("unknown review status")
	ErrDocumentNotClient = errors.New("company is not a client")
)

// DocumentKinds is the accepted document set.
var DocumentKinds = []string{"authorization_letter", "nda", "sow"}

// ValidDocumentKind reports whether kind is one of DocumentKinds.
func ValidDocumentKind(kind string) bool {
	for _, k := range DocumentKinds {
		if k == kind {
			return true
		}
	}
	return false
}

const documentCols = `id, company_id, kind, filename, stored_name, content_type, size_bytes,
       status, note, uploaded_by, uploaded_at, reviewed_by, reviewed_at`

func scanDocument(row interface{ Scan(...any) error }) (*CompanyDocument, error) {
	var d CompanyDocument
	err := row.Scan(&d.ID, &d.CompanyID, &d.Kind, &d.Filename, &d.StoredName, &d.ContentType,
		&d.SizeBytes, &d.Status, &d.Note, &d.UploadedBy, &d.UploadedAt, &d.ReviewedBy, &d.ReviewedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// CreateDocument inserts metadata for a file already written to disk.
func (d *DB) CreateDocument(companyID int64, kind, filename, storedName, contentType string, size int64, uploadedBy string) (*CompanyDocument, error) {
	if !ValidDocumentKind(kind) {
		return nil, fmt.Errorf("%w: %q", ErrDocumentKind, kind)
	}
	var isClient bool
	if err := d.QueryRow(`SELECT is_client FROM companies WHERE id=$1`, companyID).Scan(&isClient); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrCompanyNotFound
		}
		return nil, err
	}
	if !isClient {
		return nil, ErrDocumentNotClient
	}
	row := d.QueryRow(`
INSERT INTO company_documents(company_id, kind, filename, stored_name, content_type, size_bytes, uploaded_by)
VALUES ($1,$2,$3,$4,$5,$6,$7)
RETURNING `+documentCols, companyID, kind, filename, storedName, contentType, size, uploadedBy)
	return scanDocument(row)
}

// ListDocuments returns a company's documents, newest first.
func (d *DB) ListDocuments(companyID int64) ([]CompanyDocument, error) {
	rows, err := d.Query(`SELECT `+documentCols+` FROM company_documents WHERE company_id=$1 ORDER BY id DESC`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CompanyDocument{}
	for rows.Next() {
		var doc CompanyDocument
		if err := rows.Scan(&doc.ID, &doc.CompanyID, &doc.Kind, &doc.Filename, &doc.StoredName, &doc.ContentType,
			&doc.SizeBytes, &doc.Status, &doc.Note, &doc.UploadedBy, &doc.UploadedAt, &doc.ReviewedBy, &doc.ReviewedAt); err != nil {
			return nil, err
		}
		out = append(out, doc)
	}
	return out, rows.Err()
}

// DocumentByID returns one document row.
func (d *DB) DocumentByID(id int64) (*CompanyDocument, error) {
	return scanDocument(d.QueryRow(`SELECT `+documentCols+` FROM company_documents WHERE id=$1`, id))
}

// ReviewDocument records an operator decision.
func (d *DB) ReviewDocument(id int64, status, note, reviewer string) (*CompanyDocument, error) {
	if status != "approved" && status != "rejected" {
		return nil, fmt.Errorf("%w: %q", ErrDocumentStatus, status)
	}
	row := d.QueryRow(`
UPDATE company_documents
SET status=$2, note=$3, reviewed_by=$4, reviewed_at=now()
WHERE id=$1
RETURNING `+documentCols, id, status, note, reviewer)
	return scanDocument(row)
}

// DeleteDocument removes the metadata row and returns the stored name so the
// caller can delete the file.
func (d *DB) DeleteDocument(id int64) (storedName string, err error) {
	err = d.QueryRow(`DELETE FROM company_documents WHERE id=$1 RETURNING stored_name`, id).Scan(&storedName)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrDocumentNotFound
	}
	return storedName, err
}
