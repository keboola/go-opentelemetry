package telhttp_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/keboola/go-opentelemetry/telhttp"
	"github.com/keboola/go-opentelemetry/teltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// upload sends a file that is larger than the memory limit of the handler of TestHandler_RemovesTheFilesOfAnUpload.
func upload(t *testing.T, url string) {
	t.Helper()

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "big.bin")
	require.NoError(t, err)
	_, err = file.Write(make([]byte, 1<<16))
	require.NoError(t, err)
	require.NoError(t, form.Close())
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, &body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
}

func files(t *testing.T, dir string) int {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	return len(entries)
}

// recovered answers 500 for a panic, as a middleware around Handler does.
func recovered(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// net/http removes the temp files of a multipart form only when the request that it made has the form.
//
//nolint:paralleltest // NewRecorder sets the global tracer provider, and the test sets TMPDIR.
func TestHandler_RemovesTheFilesOfAnUpload(t *testing.T) {
	tests := []struct {
		name    string
		options []telhttp.Option
		panics  bool
	}{
		{name: "a request with a span"},
		{name: "a public endpoint", options: []telhttp.Option{telhttp.WithPublicEndpoint()}},
		{name: "an excluded path", options: []telhttp.Option{telhttp.WithExcludedPaths("/upload")}},
		{name: "a handler that panics", panics: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _ = teltest.NewRecorder(t)
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			parsed := 0
			mux := http.NewServeMux()
			mux.HandleFunc("POST /upload", func(_ http.ResponseWriter, r *http.Request) {
				assert.NoError(t, r.ParseMultipartForm(1<<10))
				parsed = files(t, dir)
				if tt.panics {
					panic("boom")
				}
			})
			server := httptest.NewServer(recovered(telhttp.Handler(mux, tt.options...)))

			upload(t, server.URL+"/upload")
			// Close waits for the server to end the request.
			server.Close()

			require.Equal(t, 1, parsed, "the handler has the file on disk")
			assert.Equal(t, 0, files(t, dir))
		})
	}
}
