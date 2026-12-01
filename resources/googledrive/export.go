package googledrive

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/dumbmachine/fabricate/resources/googledrive/generated"
)

// Docs Editors files have no bytes of their own: files.export converts them
// and files.get?alt=media refuses them. Other files are the reverse. The
// conversions are those Drive lists for text formats
// (https://developers.google.com/workspace/drive/api/guides/ref-export-formats);
// a seeded document's body is its text, a spreadsheet's its first sheet as CSV.
var exportFormats = map[string]map[string]bool{
	"application/vnd.google-apps.document":     {"text/plain": true, "text/markdown": true, "text/html": true},
	"application/vnd.google-apps.spreadsheet":  {"text/csv": true, "text/tab-separated-values": true},
	"application/vnd.google-apps.presentation": {"text/plain": true},
}

const notExportable = "Export only supports Docs Editors files."

type exportResponse struct {
	contentType string
	body        string
}

func (r exportResponse) VisitDriveFilesExportResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", r.contentType+"; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write([]byte(r.body))
	return err
}

func (s *server) DriveFilesExport(ctx context.Context, request generated.DriveFilesExportRequestObject) (generated.DriveFilesExportResponseObject, error) {
	file, _, err := s.loadOwned(ctx, string(request.FileId))
	if err != nil {
		return exportErr(err)
	}
	formats, editors := exportFormats[file.MimeType]
	if !editors {
		return exportErr(httpError{Status: http.StatusForbidden, Code: "PERMISSION_DENIED", Message: notExportable, Reason: "fileNotExportable"})
	}
	want := strings.TrimSpace(request.Params.MimeType)
	if !formats[want] {
		return exportErr(badRequest("The requested conversion is not supported."))
	}
	return exportResponse{contentType: want, body: convert(file.Body, want)}, nil
}

func convert(body, mimeType string) string {
	switch mimeType {
	case "text/html":
		var b strings.Builder
		b.WriteString("<html><body>")
		for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
			b.WriteString("<p>" + htmlEscape(line) + "</p>")
		}
		b.WriteString("</body></html>")
		return b.String()
	case "text/tab-separated-values":
		var lines []string
		for _, line := range strings.Split(body, "\n") {
			cells := strings.Split(line, ",")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			lines = append(lines, strings.Join(cells, "\t"))
		}
		return strings.Join(lines, "\n")
	}
	return body
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func exportErr(err error) (generated.DriveFilesExportResponseObject, error) {
	return respondErr(err, func(body generated.ErrorEnvelope, status int) generated.DriveFilesExportResponseObject {
		return generated.DriveFilesExportdefaultJSONResponse{Body: body, StatusCode: status}
	})
}

// media answers files.get?alt=media, Google's standard download parameter,
// which the curated contract does not declare: a file's bytes, or 403
// fileNotDownloadable for a Docs Editors file.
func (s *server) media(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutPrefix(r.URL.Path, "/drive/v3/files/")
		if r.Method != http.MethodGet || !ok || strings.Contains(id, "/") || r.URL.Query().Get("alt") != "media" {
			next.ServeHTTP(w, r)
			return
		}
		// Authenticate the way every other route does: let the validator
		// see the request with alt removed, and answer only if it passes.
		probe := &statusRecorder{header: http.Header{}}
		meta := r.Clone(r.Context())
		q := meta.URL.Query()
		q.Del("alt")
		meta.URL.RawQuery = q.Encode()
		next.ServeHTTP(probe, meta)
		if probe.status != http.StatusOK {
			for k, v := range probe.header {
				w.Header()[k] = v
			}
			w.WriteHeader(probe.status)
			_, _ = w.Write(probe.body)
			return
		}
		file, _, err := s.loadOwned(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "File not found: "+id+".")
			return
		}
		if _, editors := exportFormats[file.MimeType]; editors || file.MimeType == "application/vnd.google-apps.folder" {
			body := errorEnvelope(http.StatusForbidden, "PERMISSION_DENIED", "Only files with binary content can be downloaded. Use Export with Docs Editors files.")
			body.Error.Errors[0].Reason = "fileNotDownloadable"
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(body)
			return
		}
		w.Header().Set("Content-Type", file.MimeType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(file.Body))
	})
}

type statusRecorder struct {
	header http.Header
	status int
	body   []byte
}

func (r *statusRecorder) Header() http.Header { return r.header }
func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}
func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	r.body = append(r.body, b...)
	return len(b), nil
}
