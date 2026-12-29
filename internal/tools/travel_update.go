package tools

var travelUpdateActions = []string{"MAKER_CONFIRM", "UPDATE_DATA", "REVALIDATE", "CHECKER_DECISION", "RETRY_POST"}

var travelChangeKeys = map[string]struct{}{
	"lines": {}, "documents": {}, "document_employee": {}, "destination": {}, "trip_start": {}, "trip_end": {},
	"total_amount": {}, "document_result_ref": {}, "attachment_refs": {}, "maker_confirmation_ref": {},
}

func registerTravelUpdateTool(add toolAdder) {
	add(
		"odoo_update_ticket",
		"Apply one action to a travel expense ticket: Maker confirm or data update, revalidation, the Checker's decision (APPROVE, RETURN, REJECT) or a posting retry. Odoo checks the version, the actor and the state; the tool never approves or posts by itself.",
		baseProps(map[string]interface{}{
			"ticket_id": map[string]interface{}{"type": "string", "description": "Ticket id returned by odoo_create_ticket."},
			"action": map[string]interface{}{
				"type": "string", "description": "Action to apply.", "enum": travelUpdateActions,
			},
			"actor_ref":        map[string]interface{}{"type": "string", "description": "Identity of the person acting. Maker actions need the ticket's maker_ref; a Checker must differ from it."},
			"expected_version": map[string]interface{}{"type": "integer", "description": "Ticket version the caller saw. Required for every action except RETRY_POST."},
			"idempotency_key":  map[string]interface{}{"type": "string", "description": "Required for CHECKER_DECISION; the same key with the same payload returns the earlier answer."},
			"decision":         map[string]interface{}{"type": "string", "description": "For CHECKER_DECISION.", "enum": []string{"APPROVE", "RETURN", "REJECT"}},
			"note":             map[string]interface{}{"type": "string", "description": "Required for RETURN and REJECT."},
			"maker_confirmation_ref": map[string]interface{}{
				"type": "string", "description": "For MAKER_CONFIRM: reference of the Maker confirmation.",
			},
			"changes": map[string]interface{}{
				"type":        "object",
				"description": "For UPDATE_DATA: any of lines, documents, document_employee, destination, trip_start, trip_end, total_amount, document_result_ref, attachment_refs, plus a new maker_confirmation_ref.",
			},
		}),
		[]string{"ticket_id", "action", "actor_ref"},
		travelHandler("mcp_update_ticket", checkTravelUpdate),
	)
}

func checkTravelUpdate(m map[string]interface{}) (map[string]interface{}, *travelError) {
	payload := travelPayload(m)
	for _, key := range []string{"ticket_id", "actor_ref"} {
		if _, err := requireString(payload, key); err != nil {
			return nil, err
		}
	}
	action, err := requireString(payload, "action")
	if err != nil {
		return nil, err
	}
	valid := false
	for _, a := range travelUpdateActions {
		if a == action {
			valid = true
		}
	}
	if !valid {
		return nil, validationError("action must be one of MAKER_CONFIRM, UPDATE_DATA, REVALIDATE, CHECKER_DECISION, RETRY_POST")
	}
	if action != "RETRY_POST" {
		n, ok := wholeNumber(payload["expected_version"])
		if !ok || n < 1 {
			return nil, validationError("expected_version must be a positive integer")
		}
	}
	switch action {
	case "UPDATE_DATA":
		changes, ok := payload["changes"].(map[string]interface{})
		if !ok || len(changes) == 0 {
			return nil, validationError("changes is required for UPDATE_DATA")
		}
		for key := range changes {
			if _, allowed := travelChangeKeys[key]; !allowed {
				return nil, validationError("changes may not touch %s", key)
			}
		}
		if _, err := requireString(changes, "maker_confirmation_ref"); err != nil {
			return nil, validationError("a new maker_confirmation_ref is required in changes")
		}
	case "CHECKER_DECISION":
		if _, err := requireString(payload, "idempotency_key"); err != nil {
			return nil, validationError("idempotency_key is required for CHECKER_DECISION")
		}
		decision, _ := payload["decision"].(string)
		switch decision {
		case "APPROVE":
		case "RETURN", "REJECT":
			if _, err := requireString(payload, "note"); err != nil {
				return nil, validationError("note is required to return or reject")
			}
		default:
			return nil, validationError("decision must be APPROVE, RETURN or REJECT")
		}
	}
	return payload, nil
}
