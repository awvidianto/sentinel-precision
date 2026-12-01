package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
)

// uploadDoc posts a multipart file with the given kind.
func uploadDoc(t *testing.T, g *gateServer, token string, companyID int64, kind, filename, body string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	req := httptest.NewRequest("POST", "/api/companies/"+itoa(companyID)+"/documents?kind="+kind, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	g.s.Handler().ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestDocumentUploadListDownload(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.dok", "rahasia-admin-dok")
	companyID := newCompany(t, g, tok, "PT Dokumen Uji")

	code, body := uploadDoc(t, g, tok, companyID, "authorization_letter", "Surat Otorisasi.pdf", "%PDF-1.4 contoh")
	if code != 201 {
		t.Fatalf("upload: %d %v", code, body)
	}
	docID := int64(body["id"].(float64))
	if body["status"] != "pending" || body["content_type"] != "application/pdf" {
		t.Fatalf("document defaults = %v", body)
	}

	code, list := asDo(t, g, tok, "GET", "/api/companies/"+itoa(companyID)+"/documents", "")
	if code != 200 {
		t.Fatalf("list: %d %v", code, list)
	}
	if len(list["documents"].([]any)) != 1 {
		t.Fatalf("document not listed: %v", list)
	}

	req := httptest.NewRequest("GET", "/api/documents/"+itoa(docID)+"/file", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	g.s.Handler().ServeHTTP(rec, req)
	raw, _ := io.ReadAll(rec.Body)
	if rec.Code != 200 || !strings.Contains(string(raw), "%PDF-1.4") {
		t.Fatalf("download: %d %q", rec.Code, raw)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "Surat Otorisasi.pdf") {
		t.Fatalf("attachment name = %q", cd)
	}
}

func TestDocumentKindAndExtensionValidation(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.dok2", "rahasia-admin-dok2")
	companyID := newCompany(t, g, tok, "PT Dokumen Dua")

	if code, body := uploadDoc(t, g, tok, companyID, "lainnya", "a.pdf", "x"); code != 400 {
		t.Fatalf("unknown kind = %d %v", code, body)
	}
	if code, body := uploadDoc(t, g, tok, companyID, "nda", "a.exe", "x"); code != 400 {
		t.Fatalf("rejected extension = %d %v", code, body)
	}
	if code, body := uploadDoc(t, g, tok, companyID, "sow", "../../etc/passwd.txt", "x"); code != 201 {
		t.Fatalf("sanitized name = %d %v", code, body)
	}
}

func TestDocumentReviewIsOperatorOnly(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.dok3", "rahasia-admin-dok3")
	companyID := newCompany(t, g, tok, "PT Dokumen Tiga")
	code, body := uploadDoc(t, g, tok, companyID, "nda", "nda.pdf", "x")
	if code != 201 {
		t.Fatalf("upload: %d %v", code, body)
	}
	docID := itoa(int64(body["id"].(float64)))

	if code, body := asDo(t, g, tok, "POST", "/api/documents/"+docID+"/review", `{"status":"approved"}`); code != 403 {
		t.Fatalf("admin review = %d %v, want 403", code, body)
	}
	code, body = g.do(t, "POST", "/api/documents/"+docID+"/review", `{"status":"approved","note":"lengkap"}`)
	if code != 200 || body["status"] != "approved" || body["reviewed_by"] != "operator" {
		t.Fatalf("operator review = %d %v", code, body)
	}
	if code, body := g.do(t, "POST", "/api/documents/"+docID+"/review", `{"status":"selesai"}`); code != 400 {
		t.Fatalf("unknown status = %d %v", code, body)
	}
}

func TestDocumentDeleteRemovesFile(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.dok4", "rahasia-admin-dok4")
	companyID := newCompany(t, g, tok, "PT Dokumen Empat")
	code, body := uploadDoc(t, g, tok, companyID, "sow", "sow.txt", "isi")
	if code != 201 {
		t.Fatalf("upload: %d %v", code, body)
	}
	docID := int64(body["id"].(float64))

	if code, body := asDo(t, g, tok, "DELETE", "/api/documents/"+itoa(docID), ""); code != 200 {
		t.Fatalf("delete: %d %v", code, body)
	}
	if code, _ := asDo(t, g, tok, "GET", "/api/documents/"+itoa(docID)+"/file", ""); code != 404 {
		t.Fatalf("download after delete = %d, want 404", code)
	}
}

func TestDocumentOfNonClientCompanyIsHidden(t *testing.T) {
	g := newGateServer(t)
	tok := adminToken(t, g, "staf.dok5", "rahasia-admin-dok5")
	companyID := newCompany(t, g, tok, "PT Dokumen Lima")

	code, body := uploadDoc(t, g, tok, companyID, "nda", "nda.pdf", "x")
	if code != 201 {
		t.Fatalf("upload: %d %v", code, body)
	}
	docID := itoa(int64(body["id"].(float64)))

	// Unmark the client: the portal must no longer reach the document.
	if code, _ := g.do(t, "POST", "/api/companies/"+itoa(companyID)+"/client", `{"is_client":false}`); code != 200 {
		t.Fatal("unmark failed")
	}
	if code, _ := asDo(t, g, tok, "GET", "/api/documents/"+docID+"/file", ""); code != 404 {
		t.Fatalf("document of an unmarked company = %d, want 404", code)
	}
}
