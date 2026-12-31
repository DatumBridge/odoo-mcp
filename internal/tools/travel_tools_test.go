package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeOdoo struct {
	server *httptest.Server
	calls  []fakeCall
	answer func(method string, payload map[string]interface{}) interface{}
}

type fakeCall struct {
	Model   string
	Method  string
	Payload map[string]interface{}
}

func newFakeOdoo(t *testing.T, answer func(method string, payload map[string]interface{}) interface{}) *fakeOdoo {
	t.Helper()
	f := &fakeOdoo{answer: answer}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int64 `json:"id"`
			Params struct {
				Service string        `json:"service"`
				Method  string        `json:"method"`
				Args    []interface{} `json:"args"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		reply := func(result interface{}) {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": result})
		}
		if req.Params.Service == "common" {
			reply(1)
			return
		}
		call := fakeCall{Model: req.Params.Args[3].(string), Method: req.Params.Args[4].(string)}
		if list, ok := req.Params.Args[5].([]interface{}); ok && len(list) > 0 {
			call.Payload, _ = list[0].(map[string]interface{})
		}
		f.calls = append(f.calls, call)
		reply(f.answer(call.Method, call.Payload))
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeOdoo) call(t *testing.T, tool string, args map[string]interface{}) (map[string]interface{}, string) {
	t.Helper()
	_, handlers := Register()
	h, ok := handlers[tool]
	if !ok {
		t.Fatalf("tool %s is not registered", tool)
	}
	args["credentials_json"] = `{"base_url":"` + f.server.URL + `","db":"d","username":"u","api_key":"k"}`
	raw, _ := json.Marshal(args)
	res := h(raw)
	content := res["content"].([]map[string]string)
	return res, content[0]["text"]
}

func errorCode(t *testing.T, text string) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		t.Fatalf("not a travel error body: %q", text)
	}
	return body.Error.Code
}

func TestTravelChecklist(t *testing.T) {
	f := newFakeOdoo(t, func(method string, p map[string]interface{}) interface{} {
		return map[string]interface{}{"success": true, "checklist_version": "CL-01", "schema_version": "1", "items": []interface{}{}}
	})
	res, text := f.call(t, "odoo_get_ticket_checklist", map[string]interface{}{"effective_date": "2026-12-12"})
	if res["isError"] == true {
		t.Fatalf("unexpected error: %s", text)
	}
	if len(f.calls) != 1 || f.calls[0].Model != "travel.expense.ticket" || f.calls[0].Method != "mcp_get_checklist" {
		t.Fatalf("unexpected odoo call: %+v", f.calls)
	}
	if f.calls[0].Payload["ticket_type"] != "TRAVEL_EXPENSE" || f.calls[0].Payload["effective_date"] != "2026-12-12" {
		t.Fatalf("unexpected payload: %+v", f.calls[0].Payload)
	}
	if _, leaked := f.calls[0].Payload["credentials_json"]; leaked {
		t.Fatal("credentials must not be sent to Odoo as payload")
	}
}

func TestTravelChecklistValidation(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} { return nil })
	for name, args := range map[string]map[string]interface{}{
		"missing date": {},
		"bad date":     {"effective_date": "12/12/2026"},
		"bad type":     {"effective_date": "2026-12-12", "ticket_type": "LEAVE"},
	} {
		res, text := f.call(t, "odoo_get_ticket_checklist", args)
		if res["isError"] != true || errorCode(t, text) != "VALIDATION_ERROR" {
			t.Errorf("%s: expected VALIDATION_ERROR, got %s", name, text)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("invalid input must not reach Odoo, got %d calls", len(f.calls))
	}
}

func TestTravelOdooBusinessErrorIsMapped(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} {
		return map[string]interface{}{"success": false, "error": map[string]interface{}{
			"code": "CHECKLIST_NOT_FOUND", "message": "none", "retryable": false}}
	})
	res, text := f.call(t, "odoo_get_ticket_checklist", map[string]interface{}{"effective_date": "2020-01-01"})
	if res["isError"] != true || !strings.Contains(text, "CHECKLIST_NOT_FOUND") {
		t.Fatalf("expected mapped error, got %s", text)
	}
}

func validCreateArgs() map[string]interface{} {
	return map[string]interface{}{
		"idempotency_key":   "k1",
		"employee_code":     "EMP001",
		"maker_ref":         "maker-1",
		"checklist_version": "CL-01",
		"trip_start":        "2026-12-12",
		"trip_end":          "2026-12-14",
		"total_amount":      float64(8900000),
		"lines": []interface{}{
			map[string]interface{}{"category": "HOTEL", "amount": float64(3600000), "document_id": "D2", "check_in": "2026-12-12", "check_out": "2026-12-14"},
			map[string]interface{}{"category": "AIRFARE", "amount": float64(5300000), "document_id": "D1"},
		},
	}
}

func TestTravelCreateSendsPayload(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} {
		return map[string]interface{}{"success": true, "ticket_id": "TE-0001", "version": 1, "status": "PENDING_CHECKER"}
	})
	res, text := f.call(t, "odoo_create_ticket", validCreateArgs())
	if res["isError"] == true {
		t.Fatalf("unexpected error: %s", text)
	}
	if len(f.calls) != 1 || f.calls[0].Method != "mcp_create_ticket" {
		t.Fatalf("unexpected odoo call: %+v", f.calls)
	}
	if f.calls[0].Payload["idempotency_key"] != "k1" || f.calls[0].Payload["employee_code"] != "EMP001" {
		t.Fatalf("payload not forwarded: %+v", f.calls[0].Payload)
	}
	if _, leaked := f.calls[0].Payload["credentials_json"]; leaked {
		t.Fatal("credentials must not be sent to Odoo as payload")
	}
}

func TestTravelCreateValidation(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} { return nil })
	cases := map[string]func(a map[string]interface{}){
		"no idempotency key": func(a map[string]interface{}) { delete(a, "idempotency_key") },
		"no maker":           func(a map[string]interface{}) { delete(a, "maker_ref") },
		"bad trip date":      func(a map[string]interface{}) { a["trip_start"] = "12-12-2026" },
		"end before start":   func(a map[string]interface{}) { a["trip_end"] = "2026-12-01" },
		"no lines":           func(a map[string]interface{}) { a["lines"] = []interface{}{} },
		"bad category": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["category"] = "SPA"
		},
		"zero amount": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["amount"] = float64(0)
		},
		"fractional amount": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["amount"] = 10.5
		},
		"string amount": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["amount"] = "100"
		},
		"bad line date": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["check_in"] = "x"
		},
		"total mismatch":  func(a map[string]interface{}) { a["total_amount"] = float64(1) },
		"bad ticket type": func(a map[string]interface{}) { a["ticket_type"] = "LEAVE" },
	}
	for name, mutate := range cases {
		args := validCreateArgs()
		mutate(args)
		res, text := f.call(t, "odoo_create_ticket", args)
		if res["isError"] != true || errorCode(t, text) != "VALIDATION_ERROR" {
			t.Errorf("%s: expected VALIDATION_ERROR, got %s", name, text)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("invalid input must not reach Odoo, got %d calls", len(f.calls))
	}
}

func TestTravelUpdateValidation(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} { return nil })
	base := func(extra map[string]interface{}) map[string]interface{} {
		a := map[string]interface{}{"ticket_id": "TE-0001", "actor_ref": "u1", "expected_version": float64(1)}
		for k, v := range extra {
			a[k] = v
		}
		return a
	}
	cases := map[string]map[string]interface{}{
		"no action":           base(nil),
		"unknown action":      base(map[string]interface{}{"action": "DELETE"}),
		"no version":          {"ticket_id": "TE-0001", "actor_ref": "u1", "action": "REVALIDATE"},
		"fractional version":  base(map[string]interface{}{"action": "REVALIDATE", "expected_version": 1.5}),
		"update without data": base(map[string]interface{}{"action": "UPDATE_DATA"}),
		"decision no key":     base(map[string]interface{}{"action": "CHECKER_DECISION", "decision": "APPROVE"}),
		"decision unknown":    base(map[string]interface{}{"action": "CHECKER_DECISION", "idempotency_key": "k", "decision": "MAYBE"}),
		"return without note": base(map[string]interface{}{"action": "CHECKER_DECISION", "idempotency_key": "k", "decision": "RETURN"}),
		"reject without note": base(map[string]interface{}{"action": "CHECKER_DECISION", "idempotency_key": "k", "decision": "REJECT", "note": "  "}),
		"no actor":            {"ticket_id": "TE-0001", "action": "REVALIDATE", "expected_version": float64(1)},
	}
	for name, args := range cases {
		res, text := f.call(t, "odoo_update_ticket", args)
		if res["isError"] != true || errorCode(t, text) != "VALIDATION_ERROR" {
			t.Errorf("%s: expected VALIDATION_ERROR, got %s", name, text)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("invalid input must not reach Odoo, got %d calls", len(f.calls))
	}
}

func TestTravelUpdateAccepted(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} {
		return map[string]interface{}{"success": true, "accepted": true, "ticket_id": "TE-0001", "version": 2, "status": "POSTED"}
	})
	for name, args := range map[string]map[string]interface{}{
		"approve": {"ticket_id": "TE-0001", "action": "CHECKER_DECISION", "actor_ref": "c1", "expected_version": float64(1), "idempotency_key": "k", "decision": "APPROVE"},
		"reject":  {"ticket_id": "TE-0001", "action": "CHECKER_DECISION", "actor_ref": "c1", "expected_version": float64(1), "idempotency_key": "k", "decision": "REJECT", "note": "no"},
		"update":  {"ticket_id": "TE-0001", "action": "UPDATE_DATA", "actor_ref": "m1", "expected_version": float64(2), "changes": map[string]interface{}{"destination": "HN", "maker_confirmation_ref": "c2"}},
		"retry":   {"ticket_id": "TE-0001", "action": "RETRY_POST", "actor_ref": "system"},
	} {
		res, text := f.call(t, "odoo_update_ticket", args)
		if res["isError"] == true {
			t.Errorf("%s: unexpected error %s", name, text)
		}
	}
	if len(f.calls) != 4 || f.calls[0].Method != "mcp_update_ticket" {
		t.Fatalf("unexpected odoo calls: %+v", f.calls)
	}
}

func TestTravelOdooVersionConflictIsMapped(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} {
		return map[string]interface{}{"success": false, "error": map[string]interface{}{
			"code": "VERSION_CONFLICT", "message": "Ticket is at version 3, not 1", "retryable": false}}
	})
	res, text := f.call(t, "odoo_update_ticket", map[string]interface{}{
		"ticket_id": "TE-0001", "action": "REVALIDATE", "actor_ref": "m1", "expected_version": float64(1)})
	if res["isError"] != true || errorCode(t, text) != "VERSION_CONFLICT" {
		t.Fatalf("expected VERSION_CONFLICT, got %s", text)
	}
}

func TestTravelStatus(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} {
		return map[string]interface{}{"success": true, "ticket_id": "TE-0001", "status": "PENDING_CHECKER", "version": 1,
			"allowed_actions": []interface{}{"RETURN", "REJECT"}, "journal_entry_id": nil}
	})
	res, text := f.call(t, "odoo_get_ticket_status", map[string]interface{}{"ticket_id": "TE-0001"})
	if res["isError"] == true || !strings.Contains(text, "PENDING_CHECKER") {
		t.Fatalf("unexpected result: %s", text)
	}
	if f.calls[0].Method != "mcp_get_status" || f.calls[0].Payload["ticket_id"] != "TE-0001" {
		t.Fatalf("unexpected call: %+v", f.calls)
	}
	res, text = f.call(t, "odoo_get_ticket_status", map[string]interface{}{"ticket_id": " "})
	if res["isError"] != true || errorCode(t, text) != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %s", text)
	}
	if len(f.calls) != 1 {
		t.Fatalf("blank ticket_id must not reach Odoo")
	}
}

func TestTravelTicketNotFoundIsMapped(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} {
		return map[string]interface{}{"success": false, "error": map[string]interface{}{
			"code": "TICKET_NOT_FOUND", "message": "none", "retryable": false}}
	})
	res, text := f.call(t, "odoo_get_ticket_status", map[string]interface{}{"ticket_id": "TE-9"})
	if res["isError"] != true || errorCode(t, text) != "TICKET_NOT_FOUND" {
		t.Fatalf("got %s", text)
	}
}

func TestTravelCreateRejectsOutOfRangeValues(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} { return nil })
	cases := map[string]func(a map[string]interface{}){
		"amount above int32": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["amount"] = float64(1 << 31)
		},
		"negative amount": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["amount"] = float64(-1)
		},
		"huge amount": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["amount"] = 1e16
		},
		"check_out = check_in": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["check_out"] = "2026-12-12"
		},
		"negative nights": func(a map[string]interface{}) {
			a["lines"].([]interface{})[0].(map[string]interface{})["nights"] = float64(-1)
		},
		"fractional days":    func(a map[string]interface{}) { a["lines"].([]interface{})[0].(map[string]interface{})["days"] = 1.5 },
		"ticket_type number": func(a map[string]interface{}) { a["ticket_type"] = float64(1) },
	}
	for name, mutate := range cases {
		args := validCreateArgs()
		delete(args, "total_amount")
		mutate(args)
		res, text := f.call(t, "odoo_create_ticket", args)
		if res["isError"] != true || errorCode(t, text) != "VALIDATION_ERROR" {
			t.Errorf("%s: expected VALIDATION_ERROR, got %s", name, text)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("invalid input must not reach Odoo, got %d calls", len(f.calls))
	}
}

func TestTravelUpdateChangesChecks(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} { return nil })
	base := map[string]interface{}{"ticket_id": "TE-0001", "action": "UPDATE_DATA", "actor_ref": "m1", "expected_version": float64(2)}
	for name, changes := range map[string]map[string]interface{}{
		"no confirmation ref": {"destination": "HN"},
		"unknown key":         {"destination": "HN", "maker_confirmation_ref": "c2", "state": "POSTED"},
	} {
		args := map[string]interface{}{}
		for k, v := range base {
			args[k] = v
		}
		args["changes"] = changes
		res, text := f.call(t, "odoo_update_ticket", args)
		if res["isError"] != true || errorCode(t, text) != "VALIDATION_ERROR" {
			t.Errorf("%s: expected VALIDATION_ERROR, got %s", name, text)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("invalid input must not reach Odoo, got %d calls", len(f.calls))
	}
}

func TestTravelOdooFailureIsInternalAndRetryable(t *testing.T) {
	f := newFakeOdoo(t, func(string, map[string]interface{}) interface{} { return "not a dict" })
	res, text := f.call(t, "odoo_get_ticket_status", map[string]interface{}{"ticket_id": "TE-0001"})
	if res["isError"] != true || errorCode(t, text) != "INTERNAL" || !strings.Contains(text, `"retryable": true`) {
		t.Fatalf("got %s", text)
	}
}

func rawCall(t *testing.T, tool string, args map[string]interface{}, answer func(method string) interface{}) []map[string]interface{} {
	t.Helper()
	var bodies []map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int64 `json:"id"`
			Params struct {
				Service string        `json:"service"`
				Args    []interface{} `json:"args"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var result interface{} = 1
		if req.Params.Service != "common" {
			method := req.Params.Args[4].(string)
			body := map[string]interface{}{"method": method, "args": req.Params.Args[5]}
			if len(req.Params.Args) > 6 {
				body["kwargs"] = req.Params.Args[6]
			}
			bodies = append(bodies, body)
			result = answer(method)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer srv.Close()
	_, handlers := Register()
	args["credentials_json"] = `{"base_url":"` + srv.URL + `","db":"d","username":"u","api_key":"k"}`
	raw, _ := json.Marshal(args)
	handlers[tool](raw)
	return bodies
}

func TestGetEmployeeDefaultFieldsAvoidMissingColumns(t *testing.T) {
	bodies := rawCall(t, "odoo_get_employee", map[string]interface{}{"employee_id": 2}, func(string) interface{} {
		return []interface{}{map[string]interface{}{"id": 2}}
	})
	text, _ := json.Marshal(bodies)
	for _, bad := range []string{`"gender"`, `"notes"`} {
		if strings.Contains(string(text), bad) {
			t.Fatalf("default fields still ask for %s: %s", bad, text)
		}
	}
	if !strings.Contains(string(text), `"birthday"`) {
		t.Fatalf("default fields lost birthday: %s", text)
	}
}

func TestGetEmployeeUsesCallerFields(t *testing.T) {
	bodies := rawCall(t, "odoo_get_employee", map[string]interface{}{"employee_id": 2, "fields": []string{"id", "name"}}, func(string) interface{} {
		return []interface{}{map[string]interface{}{"id": 2}}
	})
	text, _ := json.Marshal(bodies)
	if !strings.Contains(string(text), `"fields":["id","name"]`) {
		t.Fatalf("caller fields not used: %s", text)
	}
}

func TestSearchEmployeesFiltersByCode(t *testing.T) {
	answer := func(method string) interface{} {
		if method == "search_count" {
			return 0
		}
		return []interface{}{}
	}
	with, _ := json.Marshal(rawCall(t, "odoo_search_employees", map[string]interface{}{"employee_code": "EMP001"}, answer))
	if !strings.Contains(string(with), `["employee_code","=","EMP001"]`) {
		t.Fatalf("domain lacks employee_code: %s", with)
	}
	without, _ := json.Marshal(rawCall(t, "odoo_search_employees", map[string]interface{}{"name": "Anh"}, answer))
	if strings.Contains(string(without), "employee_code") {
		t.Fatalf("domain has employee_code without the argument: %s", without)
	}
}

func TestSearchEmployeesSchemaListsEmployeeCode(t *testing.T) {
	defs, _ := Register()
	for _, d := range defs {
		if d.Name == "odoo_search_employees" {
			text, _ := json.Marshal(d.InputSchema)
			if !strings.Contains(string(text), "employee_code") {
				t.Fatalf("schema lacks employee_code: %s", text)
			}
			return
		}
	}
	t.Fatal("odoo_search_employees not registered")
}
