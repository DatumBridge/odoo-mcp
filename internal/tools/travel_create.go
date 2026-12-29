package tools

import (
	"fmt"
	"strings"
	"time"
)

var travelCategories = map[string]struct{}{"AIRFARE": {}, "HOTEL": {}, "MEAL": {}, "TAXI": {}}

func registerTravelCreateTool(add toolAdder) {
	add(
		"odoo_create_ticket",
		"Create a travel expense ticket in Odoo from the confirmed claim data. Odoo validates the employee and the policy, then the ticket waits for a Checker (or is blocked). Safe to repeat with the same idempotency_key.",
		baseProps(map[string]interface{}{
			"idempotency_key": map[string]interface{}{"type": "string", "description": "Unique key of this creation; the same key with the same payload returns the existing ticket."},
			"ticket_type": map[string]interface{}{
				"type": "string", "description": "Only 'TRAVEL_EXPENSE' is supported (default).", "enum": []string{travelTicketType},
			},
			"employee_code":          map[string]interface{}{"type": "string", "description": "Employee code, for example EMP001."},
			"maker_ref":              map[string]interface{}{"type": "string", "description": "Identity of the Maker who confirmed the claim."},
			"checklist_version":      map[string]interface{}{"type": "string", "description": "checklist_version returned by odoo_get_ticket_checklist."},
			"trip_start":             map[string]interface{}{"type": "string", "description": "First day of the trip (YYYY-MM-DD)."},
			"trip_end":               map[string]interface{}{"type": "string", "description": "Last day of the trip (YYYY-MM-DD)."},
			"destination":            map[string]interface{}{"type": "string", "description": "Trip destination."},
			"total_amount":           map[string]interface{}{"type": "integer", "description": "Total in VND; must equal the sum of the lines when given."},
			"document_result_ref":    map[string]interface{}{"type": "string", "description": "Reference of the document extraction result."},
			"maker_confirmation_ref": map[string]interface{}{"type": "string", "description": "Reference of the Maker confirmation."},
			"attachment_refs":        map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "description": "References of the attached files."},
			"document_employee": map[string]interface{}{
				"type": "object", "description": "Employee data read from the documents: name, department, level.",
			},
			"lines": map[string]interface{}{
				"type": "array", "description": "Expense lines.",
				"items": map[string]interface{}{
					"type":     "object",
					"required": []string{"category", "amount", "document_id"},
					"properties": map[string]interface{}{
						"category":     map[string]interface{}{"type": "string", "enum": []string{"AIRFARE", "HOTEL", "MEAL", "TAXI"}},
						"amount":       map[string]interface{}{"type": "integer", "description": "VND, positive integer."},
						"document_id":  map[string]interface{}{"type": "string"},
						"invoice_no":   map[string]interface{}{"type": "string"},
						"invoice_date": map[string]interface{}{"type": "string", "description": "YYYY-MM-DD"},
						"seller":       map[string]interface{}{"type": "string"},
						"check_in":     map[string]interface{}{"type": "string", "description": "YYYY-MM-DD (hotel)"},
						"check_out":    map[string]interface{}{"type": "string", "description": "YYYY-MM-DD (hotel)"},
						"nights":       map[string]interface{}{"type": "integer"},
						"days":         map[string]interface{}{"type": "integer"},
					},
				},
			},
			"documents": map[string]interface{}{
				"type": "array", "description": "Documents with their extracted fields: document_id, file_id, type, fields.",
				"items": map[string]interface{}{"type": "object"},
			},
		}),
		[]string{"idempotency_key", "employee_code", "maker_ref", "checklist_version", "trip_start", "trip_end", "lines"},
		travelHandler("mcp_create_ticket", checkTravelCreate),
	)
}

func checkTravelCreate(m map[string]interface{}) (map[string]interface{}, *travelError) {
	payload := travelPayload(m)
	if raw, present := payload["ticket_type"]; present && raw != nil {
		if v, ok := raw.(string); !ok || (v != "" && v != travelTicketType) {
			return nil, validationError("ticket_type must be %s", travelTicketType)
		}
	}
	for _, key := range []string{"idempotency_key", "employee_code", "maker_ref", "checklist_version"} {
		if _, err := requireString(payload, key); err != nil {
			return nil, err
		}
	}
	start, err := parseISODate(payload, "trip_start")
	if err != nil {
		return nil, err
	}
	end, err := parseISODate(payload, "trip_end")
	if err != nil {
		return nil, err
	}
	if end.Before(start) {
		return nil, validationError("trip_end must not be before trip_start")
	}
	lines, ok := payload["lines"].([]interface{})
	if !ok || len(lines) == 0 {
		return nil, validationError("lines must be a non-empty list")
	}
	var sum int64
	for i, raw := range lines {
		line, ok := raw.(map[string]interface{})
		if !ok {
			return nil, validationError("lines[%d] must be an object", i)
		}
		category, _ := line["category"].(string)
		if _, ok := travelCategories[category]; !ok {
			return nil, validationError("lines[%d].category must be AIRFARE, HOTEL, MEAL or TAXI", i)
		}
		amount, err := positiveWhole(line["amount"], fmt.Sprintf("lines[%d].amount", i))
		if err != nil {
			return nil, err
		}
		sum += amount
		if _, err := requireString(line, "document_id"); err != nil {
			return nil, validationError("lines[%d].document_id is required", i)
		}
		days := map[string]time.Time{}
		for _, key := range []string{"invoice_date", "check_in", "check_out"} {
			if v, ok := line[key].(string); ok && strings.TrimSpace(v) != "" {
				d, derr := parseISODate(line, key)
				if derr != nil {
					return nil, validationError("lines[%d].%s must be an ISO date (YYYY-MM-DD)", i, key)
				}
				days[key] = d
			}
		}
		if in, hasIn := days["check_in"]; hasIn {
			if out, hasOut := days["check_out"]; hasOut && !out.After(in) {
				return nil, validationError("lines[%d].check_out must be after check_in", i)
			}
		}
		for _, key := range []string{"nights", "days"} {
			if v, present := line[key]; present && v != nil {
				if n, ok := wholeNumber(v); !ok || n < 0 || n > maxTravelInt {
					return nil, validationError("lines[%d].%s must be a non-negative integer", i, key)
				}
			}
		}
	}
	if v, present := payload["total_amount"]; present && v != nil {
		total, err := positiveWhole(v, "total_amount")
		if err != nil {
			return nil, err
		}
		if total != sum {
			return nil, validationError("total_amount does not match the sum of the lines")
		}
	}
	return payload, nil
}
