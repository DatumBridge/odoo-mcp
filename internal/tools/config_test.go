package tools

import "testing"

func registered(t *testing.T) map[string]bool {
	t.Helper()
	descs, _ := Register()
	out := map[string]bool{}
	for _, d := range descs {
		out[d.Name] = true
	}
	return out
}

func TestProfileFullExposesEverything(t *testing.T) {
	t.Setenv("ODOO_TOOLS", "")
	t.Setenv("ODOO_MCP_TOOL_PROFILE", "full")
	got := registered(t)
	for _, name := range []string{"odoo_execute_kw", "odoo_create_ticket", "odoo_update_ticket", "odoo_get_ticket_status"} {
		if !got[name] {
			t.Errorf("full profile must expose %s", name)
		}
	}
}

func TestProfileFinanceDE(t *testing.T) {
	t.Setenv("ODOO_TOOLS", "")
	t.Setenv("ODOO_MCP_TOOL_PROFILE", "finance_de")
	got := registered(t)
	want := map[string]bool{"odoo_get_ticket_checklist": true, "odoo_get_ticket_status": true, "odoo_get_employee": true}
	if len(got) != len(want) {
		t.Fatalf("finance_de must expose exactly %v, got %v", want, got)
	}
	for name := range want {
		if !got[name] {
			t.Errorf("finance_de must expose %s", name)
		}
	}
	for _, name := range []string{"odoo_execute_kw", "odoo_create_ticket", "odoo_update_ticket", "odoo_create_employee", "odoo_update_employee"} {
		if got[name] {
			t.Errorf("finance_de must not expose %s", name)
		}
	}
}

func TestProfileCombinesWithAllowlist(t *testing.T) {
	t.Setenv("ODOO_TOOLS", "odoo_get_ticket_status,odoo_execute_kw")
	t.Setenv("ODOO_MCP_TOOL_PROFILE", "finance_de")
	got := registered(t)
	if len(got) != 1 || !got["odoo_get_ticket_status"] {
		t.Fatalf("profile and allowlist must intersect, got %v", got)
	}
}

func TestUnknownProfileExposesNothing(t *testing.T) {
	t.Setenv("ODOO_TOOLS", "")
	t.Setenv("ODOO_MCP_TOOL_PROFILE", "finnance_de")
	if got := registered(t); len(got) != 0 {
		t.Fatalf("unknown profile must expose nothing, got %v", got)
	}
}
