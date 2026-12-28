package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPDFWithoutABinaryByteOpensInItsViewer(t *testing.T) {
	r, dir := editorFileServer(t)
	for name, viewer := range map[string]bool{"text.pdf": true, "TEXT.PDF": true, "pdf.txt": false} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("%PDF-1.4\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/projects/demo/editor/file?path="+name, nil))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"binary":true`) != viewer {
			t.Errorf("%s answers %d %s", name, rec.Code, rec.Body)
		}
	}
}

func TestADownloadKeepsItsName(t *testing.T) {
	r, dir := editorFileServer(t)
	const name = "Rechnung März 2026.pdf"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/projects/demo/editor/raw?download=1&path="+url.QueryEscape(name), nil))
	if got := rec.Header().Get("Content-Disposition"); rec.Code != http.StatusOK || got != "attachment; filename*=utf-8''Rechnung%20M%C3%A4rz%202026.pdf" {
		t.Fatalf("the download answers %d %q", rec.Code, got)
	}
}
