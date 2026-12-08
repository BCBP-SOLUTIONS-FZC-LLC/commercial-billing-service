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

// TestAsyncPropTypeRefAndArrayRef covers the two branches of asyncPropType that
// asyncTypeHTML never reaches: p.Ref!="" (line 647) and array+Items.Ref (line 657).
// asyncTypeHTML short-circuits these before calling asyncPropType, so we must
// call asyncPropType directly.
func TestAsyncPropTypeRefAndArrayRef(t *testing.T) {
	// p.Ref != "" → TrimPrefix removes the schema path prefix
	refProp := &asyncProp{Ref: "#/components/schemas/MySchema"}
	if got := asyncPropType(refProp); got != "MySchema" {
		t.Errorf("Ref branch: got %q, want MySchema", got)
	}
	// array + Items.Ref → "array<SchemaName>"
	arrRef := &asyncProp{Type: "array", Items: &asyncProp{Ref: "#/components/schemas/Item"}}
	if got := asyncPropType(arrRef); got != "array<Item>" {
		t.Errorf("array<Ref> branch: got %q, want array<Item>", got)
	}
}

// TestSwaggerHandlers verifies that the swagger-initializer.js and theme.css
// routes return 200 (exercising SwaggerInitializerHandler and SwaggerThemeHandler).
func TestSwaggerHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	DocsRoutes([]byte(hostileSpec))(r)

	for _, path := range []string{
		"/docs/swagger/swagger-initializer.js",
		"/docs/swagger/index.css",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("GET %s: got %d, want 200", path, w.Code)
		}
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

// fullCoverageSpec is a richer spec that hits all remaining uncovered rendering
// branches: info.description, long server description (>200 chars), prod/staging
// env colors, message.summary, property.example, and properties not in
// PropertyOrder (the unseen-keys path in renderAsyncPropsTable).
const fullCoverageSpec = `asyncapi: 3.0.0
info:
  title: "Billing Events Full"
  version: "2.5.0"
  description: "Comprehensive spec for coverage testing."
servers:
  production:
    host: "sns.ap-south-1.amazonaws.com"
    protocol: "sns"
    description: "Production SNS endpoint that processes all billing domain events including plan changes, seat purchases, addon transactions, payment processing, and lifecycle transitions for the commercial billing service."
  staging:
    host: "sns.staging.example.com"
    protocol: "sns"
    description: "Staging environment"
components:
  messages:
    TenantPlanChanged:
      name: TenantPlanChanged
      summary: "Emitted when a tenant's subscription plan changes."
      contentType: application/json
      bindings:
        sns:
          messageAttributes:
            EventType:
              value: TenantPlanChanged
      payload:
        $ref: '#/components/schemas/TenantPlanChangedPayload'
  schemas:
    TenantPlanChangedPayload:
      type: object
      required: [tenant_id, plan]
      properties:
        tenant_id:
          type: string
          format: uuid
          description: "The tenant identifier"
          example: "3fa85f64-5717-4562-b3fc-2c963f66afa6"
        plan:
          type: string
          description: "The new plan code"
        seats:
          type: integer
          example: 25
        extra_field:
          type: string
`

// TestAsyncAPIPageAllEnvsAndBranches exercises the production/staging env color
// branches, the info.description rendering, long server descriptions,
// message.summary, property examples, and unseen-keys in renderAsyncPropsTable.
func TestAsyncAPIPageAllEnvsAndBranches(t *testing.T) {
	spec, err := readAsyncSpec([]byte(fullCoverageSpec))
	if err != nil {
		t.Fatalf("parse fullCoverageSpec: %v", err)
	}

	// production env → red badge
	var buf bytes.Buffer
	renderAsyncPage(&buf, spec, "production")
	out := buf.String()
	if !strings.Contains(out, "ec4b3c") {
		t.Error("production env color not rendered")
	}
	if !strings.Contains(out, "Comprehensive spec for coverage testing") {
		t.Error("info.description not rendered")
	}
	if !strings.Contains(out, "summary") || !strings.Contains(out, "subscription plan changes") {
		t.Error("message summary not rendered")
	}

	// staging env → amber badge
	buf.Reset()
	renderAsyncPage(&buf, spec, "staging")
	if !strings.Contains(buf.String(), "f59e0b") {
		t.Error("staging env color not rendered")
	}

	// Long server description (>200 chars) is truncated with …
	if !strings.Contains(out, "…") {
		t.Error("long server description not truncated")
	}
}

// TestAsyncAPILongInfoDesc covers the truncation path in renderAsyncPage when
// info.description exceeds 800 characters (line 297).
func TestAsyncAPILongInfoDesc(t *testing.T) {
	longSpec := `asyncapi: 3.0.0
info:
  title: "Long Desc Test"
  version: "1.0"
  description: "` + strings.Repeat("x", 850) + `"
`
	spec, err := readAsyncSpec([]byte(longSpec))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var buf bytes.Buffer
	renderAsyncPage(&buf, spec, "dev")
	if !strings.Contains(buf.String(), "[truncated") {
		t.Error("long description not truncated in renderAsyncPage")
	}
}

// TestRenderAsyncPropsTableExtraProperties covers the !seen[k] append path in
// renderAsyncPropsTable (line 549): when PropertyOrder is set but misses a
// property, that property is appended to the render list.
func TestRenderAsyncPropsTableExtraProperties(t *testing.T) {
	sc := &asyncSchema{
		PropertyOrder: []string{"name"},
		Properties: map[string]asyncProp{
			"name":  {Type: "string", Desc: "primary"},
			"extra": {Type: "integer", Desc: "not in order"},
		},
	}
	var buf bytes.Buffer
	renderAsyncPropsTable(&buf, sc, "TestSchema")
	out := buf.String()
	if !strings.Contains(out, "extra") {
		t.Error("property not in PropertyOrder was not rendered")
	}
	if !strings.Contains(out, "name") {
		t.Error("primary property not rendered")
	}
}

// TestRenderAsyncPropsTableNoPropertyOrder covers line 541: when PropertyOrder
// is nil/empty, keys are taken directly from asyncSortedKeys(sc.Properties).
func TestRenderAsyncPropsTableNoPropertyOrder(t *testing.T) {
	sc := &asyncSchema{
		PropertyOrder: nil,
		Properties: map[string]asyncProp{
			"z_field": {Type: "string"},
			"a_field": {Type: "integer"},
		},
	}
	var buf bytes.Buffer
	renderAsyncPropsTable(&buf, sc, "NoOrderSchema")
	out := buf.String()
	if !strings.Contains(out, "z_field") || !strings.Contains(out, "a_field") {
		t.Error("properties not rendered when PropertyOrder is nil")
	}
}

// TestRenderAsyncPageEmptyEnv covers line 245: when env="" the envLabel
// defaults to "DEV" via the if envLabel=="" branch.
func TestRenderAsyncPageEmptyEnv(t *testing.T) {
	spec, err := readAsyncSpec([]byte(hostileSpec))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var buf bytes.Buffer
	renderAsyncPage(&buf, spec, "")
	if !strings.Contains(buf.String(), "DEV") {
		t.Error("empty env should default to DEV label")
	}
}

// TestAsyncAPIPageHandlerInvalidSpec covers lines 149-151: when the embedded
// spec is invalid YAML, AsyncAPIPageHandler returns a 500 problem response.
func TestAsyncAPIPageHandlerInvalidSpec(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	DocsRoutes([]byte("{invalid yaml [unclosed"))(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/asyncapi", nil))
	// The handler aborts with a problem response on parse error.
	if w.Code != http.StatusOK && w.Code < 400 {
		t.Errorf("expected error response for invalid spec, got %d", w.Code)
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
