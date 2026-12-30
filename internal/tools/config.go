package tools

import (
	"os"
	"strings"
)

// toolProfiles lists the tools a named profile exposes. "full" (default) has no limit.
var toolProfiles = map[string][]string{
	"finance_de": {"odoo_get_ticket_checklist", "odoo_get_ticket_status", "odoo_get_employee"},
}

// ServerConfig captures runtime tool selection for odoo-mcp.
type ServerConfig struct {
	Allowlist map[string]struct{}
	Profile   map[string]struct{}
}

// LoadServerConfig parses ODOO_TOOLS (comma-separated list of enabled tool names)
// and ODOO_MCP_TOOL_PROFILE (full, or a named profile such as finance_de).
// Empty ODOO_TOOLS means all registered tools; a profile narrows that further.
// An unknown profile exposes no tool, so a typo never widens the surface.
func LoadServerConfig() *ServerConfig {
	cfg := &ServerConfig{}
	if raw := strings.TrimSpace(os.Getenv("ODOO_TOOLS")); raw != "" {
		cfg.Allowlist = map[string]struct{}{}
		for _, p := range strings.Split(raw, ",") {
			if p = strings.TrimSpace(p); p != "" {
				cfg.Allowlist[p] = struct{}{}
			}
		}
	}
	profile := strings.ToLower(strings.TrimSpace(os.Getenv("ODOO_MCP_TOOL_PROFILE")))
	if profile != "" && profile != "full" {
		cfg.Profile = map[string]struct{}{}
		for _, name := range toolProfiles[profile] {
			cfg.Profile[name] = struct{}{}
		}
	}
	return cfg
}

func (c *ServerConfig) toolEnabled(name string) bool {
	if c == nil {
		return true
	}
	if c.Profile != nil {
		if _, ok := c.Profile[name]; !ok {
			return false
		}
	}
	if len(c.Allowlist) == 0 {
		return true
	}
	_, ok := c.Allowlist[name]
	return ok
}
