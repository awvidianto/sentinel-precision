package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/awvidianto/sentinel-precision/db"
)

// Portal document storage.
//
// Bytes are written under <keyDir>/portal-docs/<company>/<random><ext>, i.e. outside
// the workspace root the file manager can list, and are only reachable through the
// authorised download handler. Preparation documents (TA/NDA/SoW) never block a run:
// they are evidence for the operator approval gate (F5).

const maxDocumentBytes = 25 << 20 // 25 MiB

// documentTypes maps the accepted extensions to a served content type.
var documentTypes = map[string]string{
	".pdf":  "application/pdf",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".txt":  "text/plain",
	".md":   "text/markdown",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
}

// sanitizeDocumentName keeps a display name free of separators and control chars.
func sanitizeDocumentName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '/' || r == '\\' || r == '"' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "document"
	}
	if len(name) > 120 {
		name = name[len(name)-120:]
	}
	return name
}

// documentOr404 resolves a document and, for the admin role, enforces the client
// company rule.
func (s *Server) documentOr404(w http.ResponseWriter, r *http.Request) (*db.CompanyDocument, bool) {
	pg := s.pg(w)
	if pg == nil {
		return nil, false
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid document id")
		return nil, false
	}
	doc, err := pg.DocumentByID(id)
	if errors.Is(err, db.ErrDocumentNotFound) {
		writeErr(w, 404, "document not found")
		return nil, false
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return nil, false
	}
	if !actorFrom(r).IsOperator() {
		if _, err := pg.ClientCompanyByID(doc.CompanyID); err != nil {
			writeErr(w, 404, "document not found")
			return nil, false
		}
	}
	return doc, true
}

// writeDocumentError maps store errors onto status codes.
func writeDocumentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrDocumentKind), errors.Is(err, db.ErrDocumentStatus):
		writeErr(w, 400, err.Error())
	case errors.Is(err, db.ErrDocumentNotFound):
		writeErr(w, 404, "document not found")
	case errors.Is(err, db.ErrCompanyNotClient):
		writeErr(w, 400, "company is not marked as a client")
	case errors.Is(err, db.ErrCompanyNotFound):
		writeErr(w, 404, "company not found")
	default:
		writeErr(w, 500, err.Error())
	}
}

// GET /api/companies/{id}/documents
func (s *Server) listCompanyDocuments(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, _, ok := s.clientCompanyOr404(w, r)
	if !ok {
		return
	}
	docs, err := pg.ListDocuments(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"documents": docs, "kinds": db.DocumentKinds})
}

// POST /api/companies/{id}/documents?kind=... — multipart field "file".
func (s *Server) uploadCompanyDocument(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, _, ok := s.clientCompanyOr404(w, r)
	if !ok {
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if !db.ValidDocumentKind(kind) {
		writeErr(w, 400, "kind must be authorization_letter, nda or sow")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDocumentBytes+(1<<20))
	if err := r.ParseMultipartForm(maxDocumentBytes); err != nil {
		writeErr(w, 413, "file too large or not a valid upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "field \"file\" is required")
		return
	}
	defer file.Close()

	name := sanitizeDocumentName(header.Filename)
	ext := strings.ToLower(filepath.Ext(name))
	contentType, known := documentTypes[ext]
	if !known {
		writeErr(w, 400, "accepted files: pdf, png, jpg, webp, txt, md, doc, docx")
		return
	}

	buf := make([]byte, 8)
	n, _ := io.ReadFull(file, buf)
	raw := make([]byte, n)
	copy(raw, buf[:n])

	stored := make([]byte, 8)
	if _, err := rand.Read(stored); err != nil {
		writeErr(w, 500, "could not allocate a storage name")
		return
	}
	storedName := fmt.Sprintf("%s-%s%s", hex.EncodeToString(stored), kind, ext)

	dir := filepath.Join(s.docDir, strconv.FormatInt(id, 10))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		writeErr(w, 500, "could not create the document directory")
		return
	}
	dest := filepath.Join(dir, storedName)
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		writeErr(w, 500, "could not store the file")
		return
	}
	written, copyErr := out.Write(raw)
	if copyErr == nil {
		var rest int64
		rest, copyErr = io.Copy(out, io.LimitReader(file, maxDocumentBytes+1))
		written += int(rest)
	}
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(dest)
		writeErr(w, 500, "could not store the file")
		return
	}
	if int64(written) > maxDocumentBytes {
		_ = os.Remove(dest)
		writeErr(w, 413, "file exceeds 25 MiB")
		return
	}

	doc, err := pg.CreateDocument(id, kind, name, storedName, contentType, int64(written), actorFrom(r).Username)
	if err != nil {
		_ = os.Remove(dest)
		writeDocumentError(w, err)
		return
	}
	writeJSON(w, 201, doc)
}

// GET /api/documents/{id}/file — stream the bytes as an attachment.
func (s *Server) downloadDocument(w http.ResponseWriter, r *http.Request) {
	doc, ok := s.documentOr404(w, r)
	if !ok {
		return
	}
	path := filepath.Join(s.docDir, strconv.FormatInt(doc.CompanyID, 10), doc.StoredName)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		writeErr(w, 410, "the stored file is gone")
		return
	}
	if err != nil {
		writeErr(w, 500, "could not read the file")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeErr(w, 500, "could not read the file")
		return
	}
	w.Header().Set("Content-Type", doc.ContentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\""+doc.Filename+"\"")
	w.Header().Set("Cache-Control", "private, max-age=60")
	http.ServeContent(w, r, doc.Filename, info.ModTime(), f)
}

// POST /api/documents/{id}/review — operator decision, never blocks anything.
func (s *Server) reviewDocument(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	doc, ok := s.documentOr404(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "invalid request format")
		return
	}
	updated, err := pg.ReviewDocument(doc.ID, req.Status, strings.TrimSpace(req.Note), actorFrom(r).Username)
	if err != nil {
		writeDocumentError(w, err)
		return
	}
	writeJSON(w, 200, updated)
}

// DELETE /api/documents/{id}
func (s *Server) deleteDocument(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	doc, ok := s.documentOr404(w, r)
	if !ok {
		return
	}
	storedName, err := pg.DeleteDocument(doc.ID)
	if err != nil {
		writeDocumentError(w, err)
		return
	}
	_ = os.Remove(filepath.Join(s.docDir, strconv.FormatInt(doc.CompanyID, 10), storedName))
	writeJSON(w, 200, map[string]any{"deleted": true})
}
