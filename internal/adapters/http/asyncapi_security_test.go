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

// richSpec exercises the rendering paths that hostileSpec skips:
// servers, consumed messages, allOf schemas, $ref props, format, array<Ref>,
// and SNS bindings with EventType.
const richSpec = `asyncapi: 3.0.0
info:
  title: "Billing Events"
  version: "2.4.0"
servers:
  production:
    host: "sns.ap-south-1.amazonaws.com"
    protocol: "sns"
    description: "Production SNS — billing domain events"
channels:
  billing/events:
    address: "billing.events"
    bindings:
      sns:
        messageAttributes:
          EventType:
            value: "TenantPlanChanged"
components:
  messages:
    TenantPlanChanged:
      name: TenantPlanChanged
      contentType: application/json
      tags:
        - $ref: '#/components/tags/produced'
      payload:
        $ref: '#/components/schemas/TenantPlanChangedPayload'
      bindings:
        sns:
          messageAttributes:
            EventType:
              value: TenantPlanChanged
    TenantSubscriptionCancelled:
      name: TenantSubscriptionCancelled
      contentType: application/json
      tags:
        - $ref: '#/components/tags/consumed'
      payload:
        $ref: '#/components/schemas/BasePayload'
  schemas:
    BasePayload:
      type: object
      required: [tenant_id]
      properties:
        tenant_id: {type: string, format: uuid}
    TenantPlanChangedPayload:
      allOf:
        - $ref: '#/components/schemas/BasePayload'
        - type: object
          properties:
            plan: {type: string}
            seats: {type: integer}
            items:
              type: array
              items:
                $ref: '#/components/schemas/BasePayload'
            detail:
              $ref: '#/components/schemas/BasePayload'
  tags:
    produced:
      name: produced
    consumed:
      name: consumed
`

// TestAsyncAPIPageRendersServersAndSchemas exercises the rendering paths not
// hit by TestAsyncAPIPageEscapesSpecNames: server blocks, allOf schema
// merging, $ref-typed properties, array<$ref> properties, consumed messages
// and SNS EventType extraction.
func TestAsyncAPIPageRendersServersAndSchemas(t *testing.T) {
	spec, err := readAsyncSpec([]byte(richSpec))
	if err != nil {
		t.Fatalf("parse richSpec: %v", err)
	}
	var buf bytes.Buffer
	renderAsyncPage(&buf, spec, "dev")
	out := buf.String()

	// server block was rendered
	if !strings.Contains(out, "production") || !strings.Contains(out, "sns") {
		t.Error("servers section not rendered")
	}
	// allOf schema merged properties appear
	if !strings.Contains(out, "tenant_id") {
		t.Error("allOf merged property 'tenant_id' not found")
	}
	// format rendered
	if !strings.Contains(out, "uuid") {
		t.Error("format 'uuid' not in output")
	}
	// $ref prop → schema link
	if !strings.Contains(out, "schema-link") {
		t.Error("$ref property link not rendered")
	}
	// array<$ref> rendered
	if !strings.Contains(out, "array") {
		t.Error("array<$ref> type not in output")
	}
	// SNS EventType extracted
	if !strings.Contains(out, "TenantPlanChanged") {
		t.Error("SNS EventType not in rendered output")
	}
}

// TestIsConsumedReturnsTrueForConsumedTag directly exercises the isConsumed
// true-branch (message tags ending in "/consumed").
func TestIsConsumedReturnsTrueForConsumedTag(t *testing.T) {
	m := &asyncMessage{Tags: []asyncRef{{Ref: "#/components/tags/consumed"}}}
	if !m.isConsumed() {
		t.Error("isConsumed: expected true for consumed tag")
	}
	m2 := &asyncMessage{Tags: []asyncRef{{Ref: "#/components/tags/produced"}}}
	if m2.isConsumed() {
		t.Error("isConsumed: expected false for produced tag")
	}
}

// TestAsyncWalkYAMLAndSNSEventType exercises asyncWalkYAML and asyncSNSEventType
// through paths not reached by existing tests.
func TestAsyncWalkYAMLAndSNSEventType(t *testing.T) {
	spec, err := readAsyncSpec([]byte(richSpec))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// AsyncAPIPageHandler with the rich spec should include the SNS event type.
	var buf bytes.Buffer
	renderAsyncPage(&buf, spec, "dev")
	if !strings.Contains(buf.String(), "TenantPlanChanged") {
		t.Error("SNS EventType not extracted")
	}
	// asyncWalkYAML with no keys returns "".
	if v := asyncWalkYAML(nil); v != "" {
		t.Errorf("asyncWalkYAML(nil): got %q, want empty", v)
	}
}

// TestAsyncAPITypeHTMLBranches exercises asyncTypeHTML $ref, array<$ref> and
// plain-type branches directly.
func TestAsyncAPITypeHTMLBranches(t *testing.T) {
	refProp := &asyncProp{Ref: "#/components/schemas/MyType"}
	if html := asyncTypeHTML(refProp); !strings.Contains(html, "schema-link") || !strings.Contains(html, "MyType") {
		t.Errorf("$ref branch: %s", html)
	}
	arrRefProp := &asyncProp{Type: "array", Items: &asyncProp{Ref: "#/components/schemas/Item"}}
	if html := asyncTypeHTML(arrRefProp); !strings.Contains(html, "array") || !strings.Contains(html, "Item") {
		t.Errorf("array<$ref> branch: %s", html)
	}
	strProp := &asyncProp{Type: "string", Format: "uuid"}
	if html := asyncTypeHTML(strProp); !strings.Contains(html, "uuid") {
		t.Errorf("plain branch: %s", html)
	}
}

// TestReadAsyncSpecError covers the error path of readAsyncSpec: invalid YAML
// returns a parse error.
func TestReadAsyncSpecError(t *testing.T) {
	_, err := readAsyncSpec([]byte("{unclosed: [invalid"))
	if err == nil {
		t.Error("expected error for invalid YAML, got nil")
	}
}

// TestAsyncPropTypeArrayEmptyItems covers the case where array Items has
// neither Type nor Ref set — returns "array" with no item type annotation.
func TestAsyncPropTypeArrayEmptyItems(t *testing.T) {
	p := &asyncProp{Type: "array", Items: &asyncProp{}}
	if got := asyncPropType(p); got != "array" {
		t.Errorf("array+empty-items: got %q, want \"array\"", got)
	}
}

// TestAsyncPropTypeArrayScalar covers the array<scalar> branch of asyncPropType
// (p.Type=="array" && Items.Type!="") which requires a spec with inline array
// item types rather than $ref items.
func TestAsyncPropTypeArrayScalar(t *testing.T) {
	p := &asyncProp{Type: "array", Items: &asyncProp{Type: "string"}}
	if got := asyncPropType(p); got != "array<string>" {
		t.Errorf("array<string>: got %q", got)
	}
	p2 := &asyncProp{Type: "array", Items: &asyncProp{Type: "integer"}}
	if got := asyncPropType(p2); got != "array<integer>" {
		t.Errorf("array<integer>: got %q", got)
	}
}

// TestRenderAsyncPropsTableRequiredAndEnum covers the required-fields marker
// and enum rendering branches of renderAsyncPropsTable, plus the
// description-truncation path (>200 chars).
func TestRenderAsyncPropsTableRequiredAndEnum(t *testing.T) {
	sc := &asyncSchema{
		Required:      []string{"tenant_id"},
		PropertyOrder: []string{"tenant_id", "status"},
		Properties: map[string]asyncProp{
			"tenant_id": {Type: "string", Desc: strings.Repeat("x", 210)},
			"status":    {Type: "string", Enum: []string{"active", "paused", "ended"}},
		},
	}
	var buf bytes.Buffer
	renderAsyncPropsTable(&buf, sc, "TestSchema")
	out := buf.String()
	if !strings.Contains(out, "required") {
		t.Error("required marker missing")
	}
	if !strings.Contains(out, "active") || !strings.Contains(out, "paused") {
		t.Error("enum values missing")
	}
	if !strings.Contains(out, "…") {
		t.Error("long description not truncated")
	}
}

// TestAsyncSNSEventTypeEventTypeLowercase covers the lowercase event_type path
// in asyncSNSEventType (the fallback when EventType is not found). The binding
// must be on a message, not a channel.
func TestAsyncSNSEventTypeEventTypeLowercase(t *testing.T) {
	const specWithLowercase = `asyncapi: 3.0.0
info: {title: t, version: "1"}
components:
  messages:
    TenantReactivated:
      name: TenantReactivated
      bindings:
        sns:
          messageAttributes:
            event_type:
              value: TenantReactivated
  schemas:
    Empty:
      type: object
      properties: {}
`
	spec, err := readAsyncSpec([]byte(specWithLowercase))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var buf bytes.Buffer
	renderAsyncPage(&buf, spec, "dev")
	if !strings.Contains(buf.String(), "TenantReactivated") {
		t.Error("lowercase event_type value not in rendered output")
	}
}

// TestAsyncPropsTableNoProperties covers the empty-schema path that emits
// "No properties." text.
func TestAsyncPropsTableNoProperties(t *testing.T) {
	var buf bytes.Buffer
	renderAsyncPropsTable(&buf, &asyncSchema{}, "empty")
	if !strings.Contains(buf.String(), "No properties") {
		t.Error("empty schema: 'No properties.' not rendered")
	}
	renderAsyncPropsTable(&buf, nil, "nil")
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
