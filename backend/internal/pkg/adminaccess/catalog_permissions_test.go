package adminaccess

import "testing"

func TestScopedPermissionCatalogRequiresExplicitGrant(t *testing.T) {
	for _, id := range []string{"accounts.identity.read", "accounts.usage.read", "accounts.options.write", "accounts.rate.write", "groups.list.read", "groups.capacity.read", "openai.tokens.refresh"} {
		found := false
		for _, entry := range PermissionCatalog() {
			if entry.ID == id {
				found = true
			}
		}
		if !found {
			t.Errorf("权限未登记: %s", id)
		}
	}
	if RouteAllowed(Policy{}, "POST", "/api/v1/admin/openai/refresh-token") {
		t.Fatal("旧策略不得继承新增权限")
	}
}

func TestMarketingPermissionsAreIndependent(t *testing.T) {
	routes := []struct{ permission, method, action string }{
		{"marketing.read", "GET", "campaigns"},
		{"marketing.read", "POST", "refund-preview"},
		{"marketing.write", "POST", "campaigns"},
		{"marketing.publish", "POST", "publish"},
		{"marketing.retry", "POST", "retry"},
		{"marketing.adjust", "POST", "revoke"},
	}
	for _, permission := range []string{"marketing.read", "marketing.write", "marketing.publish", "marketing.retry", "marketing.adjust"} {
		policy := Policy{GlobalPermissions: []string{permission}}
		if err := ValidatePolicy(policy); err != nil {
			t.Fatal(err)
		}
		for _, route := range routes {
			allowed := RouteAllowed(policy, route.method, "/api/v1/admin/marketing/"+route.action)
			if allowed != (permission == route.permission) {
				t.Errorf("%s: %s %s allowed = %v", permission, route.method, route.action, allowed)
			}
		}
	}
}
