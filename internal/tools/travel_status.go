package tools

func registerTravelStatusTool(add toolAdder) {
	add(
		"odoo_get_ticket_status",
		"Read the current state of a travel expense ticket: version, status, validation result, accounting preview, allowed actions, journal entry and posting error. Read-only and safe to call repeatedly.",
		baseProps(map[string]interface{}{
			"ticket_id": map[string]interface{}{"type": "string", "description": "Ticket id returned by odoo_create_ticket."},
		}),
		[]string{"ticket_id"},
		travelHandler("mcp_get_status", checkTravelStatus),
	)
}

func checkTravelStatus(m map[string]interface{}) (map[string]interface{}, *travelError) {
	id, err := requireString(m, "ticket_id")
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"ticket_id": id}, nil
}
