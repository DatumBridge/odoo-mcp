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
