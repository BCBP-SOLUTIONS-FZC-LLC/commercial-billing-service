package http

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

const hostileSpec = `asyncapi: 3.0.0
info: {title: "t", version: "1"}
components:
  messages:
    'm"><script>alert(1)</script>':
      name: x
      payload: {$ref: '#/components/schemas/s'}
  schemas:
    'a"onmouseover="alert(2)':
      type: object
      properties:
        "k'); alert(3);//": {type: [integer, 'null']}
`

// The /asyncapi page is rendered from the embedded spec, but a hostile message
// or property name must still never become markup or script: every attribute
// value is escaped, and the copy handler is a data attribute, not inline JS.
func TestAsyncAPIPageEscapesSpecNames(t *testing.T) {
	spec, err := readAsyncSpec([]byte(hostileSpec))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var buf bytes.Buffer
	renderAsyncPage(&buf, spec, "dev")
	out := buf.String()
	for _, bad := range []string{`<script>alert(1)`, `"onmouseover="`, `copyText('`, `onclick="copyText`, `fonts.googleapis.com`, `fonts.gstatic.com`} {
		if strings.Contains(out, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
	if !strings.Contains(out, `data-copy="`) {
		t.Error("property cells lose their copy handler")
	}
	if !strings.Contains(out, "integer | null") {
		t.Error("a union type is not rendered")
	}
}

// Both documentation pages send a strict header set: no referrer, no framing,
// no <base>/form targets; /asyncapi loads nothing from another origin; the
// Swagger page admits only the pinned swagger-ui-dist path, with SRI on every
// asset it loads from there.
func TestDocsPagesSecurityHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	DocsRoutes([]byte(hostileSpec))(r)

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	for _, path := range []string{"/asyncapi", "/docs/swagger/index.html"} {
		w := get(path)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", path, w.Code)
		}
		h := w.Header()
		csp := h.Get("Content-Security-Policy")
		if h.Get("Referrer-Policy") != "no-referrer" || h.Get("X-Frame-Options") != "DENY" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: headers %v", path, h)
		}
		for _, want := range []string{"base-uri 'none'", "form-action 'none'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP lacks %s: %s", path, want, csp)
			}
		}
	}
	if csp := get("/asyncapi").Header().Get("Content-Security-Policy"); strings.Contains(csp, "http") || !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("/asyncapi CSP admits another origin: %s", csp)
	}
	sw := get("/docs/swagger/index.html")
	if csp := sw.Header().Get("Content-Security-Policy"); !strings.Contains(csp, swaggerUIPin) || strings.Contains(csp, "https://unpkg.com ") || strings.Contains(csp, "https://unpkg.com;") {
		t.Errorf("Swagger CSP must name the pinned path only: %s", csp)
	}
	body := sw.Body.String()
	if strings.Contains(body, "swagger-ui-dist@5/") || strings.Count(body, "integrity=\"sha384-") != 3 {
		t.Errorf("Swagger page must pin the version and carry 3 SRI hashes: %s", body)
	}
}
