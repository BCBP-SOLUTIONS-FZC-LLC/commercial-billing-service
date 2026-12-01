package contract

// Usage & Metering → Billing contract for UsagePeriodClosed on
// usage-billing-q (BL-OQ-24, closed in LLD rev 0.79; §7.2, §8.12). The
// producer's payload schema is vendored in
// testdata/producers/commercial-usage-metering (commit in
// testdata/producers/README.md). Three checks:
//  1. compatibility: every field Billing's schema requires, the producer's
//     schema requires too, with the same type;
//  2. samples of every case the producer sends (a normal month, the two
//     parts of a conversion month, a correction with revision + 1, limits
//     {}) pass both schemas;
//  3. each sample decodes through Billing's real consumer handler into the
//     record Billing stores (limits as sent, revision kept).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/adapters/consumer"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/adapters/eventbus"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

const (
	usageProducerSchema = "commercial-usage-metering/usage_period_closed.json"
	billingUsageSchema  = "../../internal/adapters/eventbus/schemas/usage_period_closed.json"
	usageTenant         = "aaaaaaaa-0000-4000-8000-000000000001"
)

// usageSamples are the producer's cases (Usage & Metering hand-off B-2, B-5;
// the monthly sample is their LLD §8.5 worked example).
var usageSamples = map[string]string{
	"monthly": `{"tenant_id":"` + usageTenant + `","period_start":"2026-11-01T00:00:00Z","period_end":"2026-12-01T00:00:00Z",
		"tokens_total":5400000,"api_requests_total":1934110,"addon_consumed":400000,
		"limits":{"llm_token_quota_monthly":6000000,"base_token_quota":5000000,"api_request_budget_monthly":2500000,"api_rate_limit_rps":50,"model_tier":"standard","entitlement_version":44},
		"period_kind":"monthly","revision":1,"tokens_platform":120440,"is_trial":false,"plan_code":"pro","ingest_complete":true,
		"close_run_id":"0193f1e2-0000-7000-8000-000000000001"}`,
	"conversion_trial_part": `{"tenant_id":"` + usageTenant + `","period_start":"2026-11-01T00:00:00Z","period_end":"2026-11-18T09:30:00Z",
		"tokens_total":800000,"api_requests_total":1200,"addon_consumed":0,"limits":{"llm_token_quota_monthly":1000000,"model_tier":"standard"},
		"period_kind":"monthly","revision":1,"is_trial":true,"plan_code":null,"ingest_complete":true,"close_run_id":"0193f1e2-0000-7000-8000-000000000002"}`,
	"conversion_paid_part": `{"tenant_id":"` + usageTenant + `","period_start":"2026-11-18T09:30:00Z","period_end":"2026-12-01T00:00:00Z",
		"tokens_total":2100000,"api_requests_total":40000,"addon_consumed":0,"limits":{"llm_token_quota_monthly":5000000,"model_tier":"standard"},
		"period_kind":"conversion_split","revision":1,"is_trial":false,"plan_code":"pro","ingest_complete":true,"close_run_id":"0193f1e2-0000-7000-8000-000000000003"}`,
	"correction": `{"tenant_id":"` + usageTenant + `","period_start":"2026-11-01T00:00:00Z","period_end":"2026-12-01T00:00:00Z",
		"tokens_total":5410000,"api_requests_total":1934200,"addon_consumed":410000,"limits":{"llm_token_quota_monthly":6000000},
		"period_kind":"monthly","revision":2,"is_trial":false,"plan_code":"pro","ingest_complete":true,"close_run_id":"0193f1e2-0000-7000-8000-000000000004"}`,
	"limits_unknown": `{"tenant_id":"` + usageTenant + `","period_start":"2026-11-01T00:00:00Z","period_end":"2026-12-01T00:00:00Z",
		"tokens_total":0,"api_requests_total":0,"addon_consumed":0,"limits":{},"period_kind":"monthly","revision":1,"is_trial":true,
		"plan_code":null,"ingest_complete":true,"close_run_id":"0193f1e2-0000-7000-8000-000000000005"}`,
}

func producerSchemaFile(t *testing.T) string {
	t.Helper()
	return filepath.Join("testdata", "producers", usageProducerSchema)
}

func compileFile(t *testing.T, path string) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(path, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type objSchema struct {
	Required   []string `json:"required"`
	Properties map[string]struct {
		Type any `json:"type"`
	} `json:"properties"`
}

func readObjSchema(t *testing.T, path string) objSchema {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s objSchema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// 1. Everything Billing requires, the producer guarantees, with the same type.
func TestUsagePeriodClosedProducerGuaranteesBillingRequired(t *testing.T) {
	ours, theirs := readObjSchema(t, billingUsageSchema), readObjSchema(t, producerSchemaFile(t))
	for _, f := range ours.Required {
		if !slices.Contains(theirs.Required, f) {
			t.Errorf("Billing requires %s; Usage & Metering does not", f)
		}
		if a, b := jsonText(ours.Properties[f].Type), jsonText(theirs.Properties[f].Type); a != b {
			t.Errorf("%s: Billing type %s, Usage & Metering type %s", f, a, b)
		}
	}
	for _, f := range []string{"addon_consumed", "revision"} {
		if a, b := jsonText(ours.Properties[f].Type), jsonText(theirs.Properties[f].Type); a != b {
			t.Errorf("optional %s: Billing type %s, Usage & Metering type %s", f, a, b)
		}
	}
}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

// 2 and 3. Every case passes both schemas and decodes into the stored record.
func TestUsagePeriodClosedSamplesDecode(t *testing.T) {
	theirs := compileFile(t, producerSchemaFile(t))
	own, err := eventbus.LoadSchemas()
	if err != nil {
		t.Fatal(err)
	}
	for name, payload := range usageSamples {
		t.Run(name, func(t *testing.T) {
			v, err := jsonschema.UnmarshalJSON(strings.NewReader(payload))
			if err != nil {
				t.Fatal(err)
			}
			if err := theirs.Validate(v); err != nil {
				t.Fatalf("Usage & Metering's schema: %v", err)
			}
			if err := own.ValidateConsumed("UsagePeriodClosed", []byte(payload)); err != nil {
				t.Fatalf("Billing's schema: %v", err)
			}
			repo := &usageRepo{}
			uc := &app.UsageConsumer{Inbox: passInbox{}, Usage: repo}
			at := time.Date(2026, 12, 1, 0, 5, 0, 0, time.UTC)
			env := events.NewEnvelope("UsagePeriodClosed", "commercial-usage-metering", json.RawMessage(payload), events.WithTenantID(usageTenant))
			env.Timestamp = at
			if err := consumer.UsageBilling(uc, own.ValidateConsumed, nil)(context.Background(), env); err != nil {
				t.Fatalf("consumer: %v", err)
			}
			if len(repo.got) != 1 {
				t.Fatalf("stored %d records", len(repo.got))
			}
			r := repo.got[0]
			var want struct {
				PeriodStart time.Time       `json:"period_start"`
				Tokens      int64           `json:"tokens_total"`
				Addon       int64           `json:"addon_consumed"`
				Limits      json.RawMessage `json:"limits"`
				Revision    int             `json:"revision"`
			}
			if err := json.Unmarshal([]byte(payload), &want); err != nil {
				t.Fatal(err)
			}
			if r.TenantID != usageTenant || !r.PeriodStart.Equal(want.PeriodStart) || r.TokensTotal != want.Tokens || r.AddonConsumed != want.Addon ||
				string(r.Limits) != string(want.Limits) || r.Revision == nil || *r.Revision != want.Revision || !r.SourceEventTime.Equal(at) {
				t.Fatalf("record %+v (revision %v)", r, r.Revision)
			}
		})
	}
}

type passInbox struct{}

func (passInbox) RunOnce(ctx context.Context, _, _, _, _ string, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type usageRepo struct{ got []domain.UsagePeriodRecord }

func (r *usageRepo) Upsert(_ context.Context, u domain.UsagePeriodRecord) (bool, error) {
	r.got = append(r.got, u)
	return true, nil
}
