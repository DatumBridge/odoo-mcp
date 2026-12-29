package tools

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/datumbridge/odoo-mcp/internal/mcp"
	"github.com/datumbridge/odoo-mcp/internal/odoo"
)

const travelModel = "travel.expense.ticket"

const travelTicketType = "TRAVEL_EXPENSE"

var travelCredentialKeys = []string{"credentials_json", "credentials_path"}

type travelError struct {
	Code    string
	Message string
}

func (e *travelError) Error() string { return e.Message }

func validationError(format string, a ...interface{}) *travelError {
	return &travelError{Code: "VALIDATION_ERROR", Message: fmt.Sprintf(format, a...)}
}

func travelErrorResult(code, message string, retryable bool) map[string]interface{} {
	body, _ := json.MarshalIndent(map[string]interface{}{
		"success": false,
		"error": map[string]interface{}{
			"code":      code,
			"message":   message,
			"retryable": retryable,
		},
	}, "", "  ")
	return mcp.ToolResultError(string(body))
}

func registerTravelTools(add toolAdder) {
	registerTravelChecklistTool(add)
	registerTravelCreateTool(add)
	registerTravelUpdateTool(add)
	registerTravelStatusTool(add)
}

// travelPayload copies the tool arguments without the credential fields.
func travelPayload(m map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		skip := false
		for _, c := range travelCredentialKeys {
			if k == c {
				skip = true
				break
			}
		}
		if !skip {
			out[k] = v
		}
	}
	return out
}

func requireString(m map[string]interface{}, key string) (string, *travelError) {
	v, ok := m[key].(string)
	if !ok || strings.TrimSpace(v) == "" {
		return "", validationError("%s is required", key)
	}
	return strings.TrimSpace(v), nil
}

func parseISODate(m map[string]interface{}, key string) (time.Time, *travelError) {
	raw, err := requireString(m, key)
	if err != nil {
		return time.Time{}, err
	}
	d, perr := time.Parse("2006-01-02", raw)
	if perr != nil {
		return time.Time{}, validationError("%s must be an ISO date (YYYY-MM-DD)", key)
	}
	return d, nil
}

// wholeNumber accepts a JSON number that has no fractional part.
func wholeNumber(v interface{}) (int64, bool) {
	switch t := v.(type) {
	case float64:
		if t != math.Trunc(t) || math.IsInf(t, 0) || math.IsNaN(t) || math.Abs(t) > maxTravelInt {
			return 0, false
		}
		return int64(t), true
	case json.Number:
		n, err := t.Int64()
		return n, err == nil
	case int:
		return int64(t), true
	case int64:
		return t, true
	}
	return 0, false
}

// maxTravelInt is the largest value an Odoo integer column holds.
const maxTravelInt = math.MaxInt32

func positiveWhole(v interface{}, name string) (int64, *travelError) {
	n, ok := wholeNumber(v)
	if !ok || n <= 0 || n > maxTravelInt {
		return 0, validationError("%s must be a positive integer up to %d", name, maxTravelInt)
	}
	return n, nil
}

// callTravel runs one public method of the travel expense addon and maps its answer.
func callTravel(client *odoo.Client, method string, payload map[string]interface{}) map[string]interface{} {
	c, cancel := ctx()
	defer cancel()
	res, err := client.ExecuteKW(c, travelModel, method, []interface{}{payload}, nil)
	if err != nil {
		log.Printf("travel expense %s: %v", method, err)
		return travelErrorResult("INTERNAL", "Odoo is unreachable or refused the call", true)
	}
	body, ok := res.(map[string]interface{})
	if !ok {
		return travelErrorResult("INTERNAL", "unexpected answer from Odoo", true)
	}
	if success, _ := body["success"].(bool); !success {
		if e, ok := body["error"].(map[string]interface{}); ok {
			code, _ := e["code"].(string)
			message, _ := e["message"].(string)
			retry, _ := e["retryable"].(bool)
			return travelErrorResult(code, message, retry)
		}
		return travelErrorResult("INTERNAL", "Odoo refused the request", true)
	}
	return jsonResult(body)
}

func travelHandler(method string, check func(map[string]interface{}) (map[string]interface{}, *travelError)) mcp.ToolHandler {
	return func(args json.RawMessage) map[string]interface{} {
		client, m, err := clientFrom(args)
		if err != nil {
			return travelErrorResult("FORBIDDEN", "Odoo credentials are missing or invalid", false)
		}
		payload, terr := check(m)
		if terr != nil {
			return travelErrorResult(terr.Code, terr.Message, false)
		}
		return callTravel(client, method, payload)
	}
}
