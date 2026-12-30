package tools

func registerTravelChecklistTool(add toolAdder) {
	add(
		"odoo_get_ticket_checklist",
		"Get the document checklist and field schema that applies to a travel expense ticket type on a given date (Odoo checklist, versioned).",
		baseProps(map[string]interface{}{
			"ticket_type": map[string]interface{}{
				"type":        "string",
				"description": "Ticket type. Only 'TRAVEL_EXPENSE' is supported (default).",
				"enum":        []string{travelTicketType},
			},
			"effective_date": map[string]interface{}{
				"type":        "string",
				"description": "Date that selects the checklist version, normally the trip start date (YYYY-MM-DD).",
			},
		}),
		[]string{"effective_date"},
		travelHandler("mcp_get_checklist", checkTravelChecklist),
	)
}

func checkTravelChecklist(m map[string]interface{}) (map[string]interface{}, *travelError) {
	ticketType := travelTicketType
	if raw, present := m["ticket_type"]; present && raw != nil {
		if _, isString := raw.(string); !isString {
			return nil, validationError("ticket_type must be %s", travelTicketType)
		}
	}
	if v, ok := m["ticket_type"].(string); ok && v != "" {
		ticketType = v
	}
	if ticketType != travelTicketType {
		return nil, validationError("ticket_type must be %s", travelTicketType)
	}
	d, err := parseISODate(m, "effective_date")
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"ticket_type":    ticketType,
		"effective_date": d.Format("2006-01-02"),
	}, nil
}
