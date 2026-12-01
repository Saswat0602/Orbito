package parity

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// ResponseSnapshot captures an HTTP response for parity comparison.
type ResponseSnapshot struct {
	StatusCode    int
	ContentType   string
	CorrelationID string
	Body          []byte
}

// Mismatch describes a single parity discrepancy between NestJS and Go responses.
type Mismatch struct {
	Field    string `json:"field"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

// CompareOptions controls strictness for dynamic fields and headers.
type CompareOptions struct {
	IgnoreCorrelationID bool
	DynamicKeys         map[string]bool
}

// DefaultDynamicKeys lists fields whose values naturally differ across runs or servers.
func DefaultDynamicKeys() map[string]bool {
	return map[string]bool{
		"id": true, "createdAt": true, "updatedAt": true, "timestamp": true,
		"uptime": true, "latency": true, "token": true, "accessToken": true,
		"refreshToken": true, "expiresAt": true, "requestId": true,
	}
}

// CompareResponses verifies status code, content-type, correlation ID, and JSON structure parity.
func CompareResponses(nestResp, goResp ResponseSnapshot, opts CompareOptions) []Mismatch {
	var diffs []Mismatch

	if nestResp.StatusCode != goResp.StatusCode {
		diffs = append(diffs, Mismatch{
			Field:    "statusCode",
			Expected: fmt.Sprintf("%d", nestResp.StatusCode),
			Actual:   fmt.Sprintf("%d", goResp.StatusCode),
		})
	}

	nestCT := normalizeMediaType(nestResp.ContentType)
	goCT := normalizeMediaType(goResp.ContentType)
	if nestCT != "" && goCT != "" && nestCT != goCT {
		diffs = append(diffs, Mismatch{
			Field:    "header.content-type",
			Expected: nestCT,
			Actual:   goCT,
		})
	}

	if !opts.IgnoreCorrelationID && nestResp.CorrelationID != "" && nestResp.CorrelationID != goResp.CorrelationID {
		diffs = append(diffs, Mismatch{
			Field:    "header.x-correlation-id",
			Expected: nestResp.CorrelationID,
			Actual:   goResp.CorrelationID,
		})
	}

	if len(nestResp.Body) == 0 && len(goResp.Body) == 0 {
		return diffs
	}

	if strings.Contains(nestCT, "application/json") || looksLikeJSON(nestResp.Body) {
		var nestVal, goVal any
		nErr := json.Unmarshal(nestResp.Body, &nestVal)
		gErr := json.Unmarshal(goResp.Body, &goVal)
		if nErr != nil || gErr != nil {
			diffs = append(diffs, Mismatch{
				Field:    "body.json",
				Expected: fmt.Sprintf("valid json (err=%v)", nErr),
				Actual:   fmt.Sprintf("valid json (err=%v)", gErr),
			})
			return diffs
		}
		dyn := opts.DynamicKeys
		if dyn == nil {
			dyn = DefaultDynamicKeys()
		}
		compareJSONValue("$", nestVal, goVal, dyn, &diffs)
	}

	return diffs
}

func compareJSONValue(path string, exp, act any, dyn map[string]bool, diffs *[]Mismatch) {
	if exp == nil && act == nil {
		return
	}
	if exp == nil || act == nil {
		*diffs = append(*diffs, Mismatch{
			Field:    path,
			Expected: fmt.Sprintf("%T(%v)", exp, exp),
			Actual:   fmt.Sprintf("%T(%v)", act, act),
		})
		return
	}

	expKind := reflect.TypeOf(exp).Kind()
	actKind := reflect.TypeOf(act).Kind()
	if expKind != actKind {
		*diffs = append(*diffs, Mismatch{
			Field:    path,
			Expected: expKind.String(),
			Actual:   actKind.String(),
		})
		return
	}

	switch typedExp := exp.(type) {
	case map[string]any:
		typedAct := act.(map[string]any)
		compareJSONObjects(path, typedExp, typedAct, dyn, diffs)
	case []any:
		typedAct := act.([]any)
		if len(typedExp) > 0 && len(typedAct) > 0 {
			compareJSONValue(path+"[0]", typedExp[0], typedAct[0], dyn, diffs)
		}
	default:
		key := leafKey(path)
		if dyn[key] {
			return
		}
		if !reflect.DeepEqual(exp, act) {
			*diffs = append(*diffs, Mismatch{
				Field:    path,
				Expected: fmt.Sprintf("%v", exp),
				Actual:   fmt.Sprintf("%v", act),
			})
		}
	}
}

func compareJSONObjects(path string, exp, act map[string]any, dyn map[string]bool, diffs *[]Mismatch) {
	keys := make([]string, 0, len(exp))
	for k := range exp {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		actVal, ok := act[k]
		if !ok {
			*diffs = append(*diffs, Mismatch{
				Field:    path + "." + k,
				Expected: "present",
				Actual:   "missing",
			})
			continue
		}
		compareJSONValue(path+"."+k, exp[k], actVal, dyn, diffs)
	}
}

func normalizeMediaType(raw string) string {
	parts := strings.Split(raw, ";")
	return strings.TrimSpace(strings.ToLower(parts[0]))
}

func looksLikeJSON(b []byte) bool {
	trimmed := strings.TrimSpace(string(b))
	return strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")
}

func leafKey(path string) string {
	idx := strings.LastIndex(path, ".")
	if idx == -1 {
		return path
	}
	return path[idx+1:]
}
