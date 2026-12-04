package app

import (
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

func TestRejectSystemCaller(t *testing.T) {
	if err := RejectSystemCaller(Caller{UserID: "user-1"}); err != nil {
		t.Fatalf("normal caller rejected: %v", err)
	}
	if err := RejectSystemCaller(Caller{UserID: domain.CommercialSystemPrincipal}); err == nil {
		t.Fatal("commercial-system UserID not rejected")
	}
	if err := RejectSystemCaller(Caller{Roles: []string{domain.RoleCommercialSystem}}); err == nil {
		t.Fatal("commercial-system role not rejected")
	}
}

func TestRequireTenantMatch(t *testing.T) {
	if err := RequireTenantMatch(Caller{TenantID: tenantA}, tenantA); err != nil {
		t.Fatalf("matching tenant: %v", err)
	}
	if err := RequireTenantMatch(Caller{TenantID: tenantA}, "other"); err == nil {
		t.Fatal("mismatched tenant not rejected")
	}
	if err := RequireTenantMatch(Caller{TenantID: ""}, tenantA); err == nil {
		t.Fatal("empty tenant-id not rejected")
	}
}

func TestRequirePermission(t *testing.T) {
	c := Caller{Roles: []string{domain.RoleTenantOwner}}
	if err := RequirePermission(c, domain.PermSubscriptionManage); err != nil {
		t.Fatalf("has permission: %v", err)
	}
	if err := RequirePermission(Caller{}, domain.PermSubscriptionManage); err == nil {
		t.Fatal("missing permission not rejected")
	}
}

func TestRequirePlatformOperator(t *testing.T) {
	op := Caller{Roles: []string{domain.RolePlatformOperator}}
	if err := RequirePlatformOperator(op, true, false); err != nil {
		t.Fatalf("operator live: %v", err)
	}
	if err := RequirePlatformOperator(op, false, true); err != nil {
		t.Fatalf("dev mode: %v", err)
	}
	if err := RequirePlatformOperator(Caller{}, true, false); err == nil {
		t.Fatal("missing operator role not rejected")
	}
	if err := RequirePlatformOperator(op, false, false); err == nil {
		t.Fatal("operator path disabled not rejected")
	}
}

func TestRequirePCIReviewer(t *testing.T) {
	if err := RequirePCIReviewer(Caller{Roles: []string{domain.RolePCIOwnerReviewer}}); err != nil {
		t.Fatalf("has pci role: %v", err)
	}
	if err := RequirePCIReviewer(Caller{}); err == nil {
		t.Fatal("missing pci role not rejected")
	}
}

func TestRequireBFFCaller(t *testing.T) {
	allowed := "cluster.local/ns/bff/sa/bff-signup"
	if err := RequireBFFCaller(Caller{Principal: allowed}, allowed); err != nil {
		t.Fatalf("matching principal: %v", err)
	}
	if err := RequireBFFCaller(Caller{Principal: "other"}, allowed); err == nil {
		t.Fatal("wrong principal not rejected")
	}
	if err := RequireBFFCaller(Caller{Principal: allowed}, ""); err == nil {
		t.Fatal("empty allowed not rejected")
	}
}

func TestCallerPermissions(t *testing.T) {
	c := Caller{Roles: []string{domain.RoleTenantOwner}}
	perms := CallerPermissions(c)
	if len(perms) == 0 {
		t.Fatal("expected permissions for billing_manager")
	}
	empty := CallerPermissions(Caller{})
	if len(empty) != 0 {
		t.Fatalf("expected no permissions for empty caller, got %v", empty)
	}
}

func TestRequireNotificationCaller(t *testing.T) {
	allowed := "cluster.local/ns/notification/sa/notification-router"
	if err := RequireNotificationCaller(Caller{Principal: allowed}, allowed); err != nil {
		t.Fatalf("matching principal: %v", err)
	}
	if err := RequireNotificationCaller(Caller{Principal: "cluster.local/ns/bff/sa/bff-signup"}, allowed); err == nil {
		t.Fatal("wrong principal not rejected")
	}
	if err := RequireNotificationCaller(Caller{Principal: allowed}, ""); err == nil {
		t.Fatal("empty allowed not rejected")
	}
}
