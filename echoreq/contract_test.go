package echoreq

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The vendored spec (testdata/echo-openapi-v2.json) is the trimmed OpenAPI document Echo
// publishes at https://api.echohq.com/swagger/v2-json. Refresh it with scripts/sync-openapi.py;
// CI does so on a schedule and opens a PR, and these tests then show whether the client
// still matches. They run offline against the vendored file.

type spec map[string]any

func loadSpec(t *testing.T) spec {
	t.Helper()
	b, err := os.ReadFile("testdata/echo-openapi-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var s spec
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func get(v any, keys ...string) any {
	for _, k := range keys {
		if sp, ok := v.(spec); ok {
			v = map[string]any(sp)
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func (s spec) op(t *testing.T, method, path string) map[string]any {
	t.Helper()
	op, _ := get(s, "paths", path, method).(map[string]any)
	if op == nil {
		t.Fatalf("the spec has no %s %s: the API changed under echoreq", strings.ToUpper(method), path)
	}
	return op
}

// schema resolves a $ref (or returns the node itself).
func (s spec) schema(node any) map[string]any {
	m, _ := node.(map[string]any)
	if ref, ok := m["$ref"].(string); ok {
		m, _ = get(s, "components", "schemas", ref[strings.LastIndex(ref, "/")+1:]).(map[string]any)
	}
	return m
}

func (s spec) responseSchema(t *testing.T, method, path, code string) map[string]any {
	t.Helper()
	return s.schema(get(s.op(t, method, path), "responses", code, "content", "application/json", "schema"))
}

// checkStruct fails if a JSON field the Go struct decodes is missing from the schema or has an
// incompatible type.
func (s spec) checkStruct(t *testing.T, sch map[string]any, v any) {
	t.Helper()
	props, _ := sch["properties"].(map[string]any)
	rt := reflect.TypeOf(v)
	for i := range rt.NumField() {
		f := rt.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		p := s.schema(props[name])
		if p == nil {
			t.Errorf("%s.%s: the spec no longer has %q", rt.Name(), f.Name, name)
			continue
		}
		var want []string
		switch f.Type.Kind() {
		case reflect.String:
			want = []string{"string"}
		case reflect.Int:
			want = []string{"integer", "number"}
		case reflect.Bool:
			want = []string{"boolean"}
		case reflect.Slice:
			want = []string{"array"}
		}
		if typ, _ := p["type"].(string); want != nil && typ != "" && !slices.Contains(want, typ) {
			t.Errorf("%s.%s: the spec types %q as %s, the client decodes %s", rt.Name(), f.Name, name, typ, f.Type.Kind())
		}
	}
}

func TestSpecHasEveryOperationEchoreqCalls(t *testing.T) {
	s := loadSpec(t)
	for _, o := range [][2]string{
		{"get", "/api/v2/auth/token"},
		{"get", "/api/v2/auth/me"},
		{"get", "/api/v2/packages/{source}/{name}"},
		{"get", "/api/v2/packages/{source}/{name}/versions"},
		{"get", "/api/v2/requests"},
		{"post", "/api/v2/requests"},
		{"get", "/api/v2/requests/status/{requestId}"},
		{"get", "/api/v2/images/{digest}/sboms"},
		{"get", "/api/v2/images/{digest}/sbom/{sbomDigest}/download"},
	} {
		s.op(t, o[0], o[1])
	}
}

func TestSpecPermissionsTheDocsTell(t *testing.T) {
	s := loadSpec(t)
	has := func(method, path, perm string) bool {
		ps, _ := get(s.op(t, method, path), "x-required-permissions").([]any)
		return slices.Contains(ps, any(perm))
	}
	for _, c := range []struct{ method, path, perm string }{
		{"post", "/api/v2/requests", "image_requests.write"},
		{"get", "/api/v2/requests", "image_requests.read"},
		{"get", "/api/v2/requests/status/{requestId}", "image_requests.read"},
		{"get", "/api/v2/packages/{source}/{name}", "repositories.read"},
		{"get", "/api/v2/packages/{source}/{name}/versions", "repositories.read"},
	} {
		if !has(c.method, c.path, c.perm) {
			t.Errorf("%s %s no longer lists %s: update the README and the CLI usage text", strings.ToUpper(c.method), c.path, c.perm)
		}
	}
}

func TestSpecCreateRequestBody(t *testing.T) {
	s := loadSpec(t)
	body := s.schema(get(s.op(t, "post", "/api/v2/requests"), "requestBody", "content", "application/json", "schema"))
	props, _ := body["properties"].(map[string]any)
	if props["requestedValues"] == nil || props["type"] == nil {
		t.Fatalf("POST /requests body lost requestedValues or type: %v", body)
	}
	if enum, _ := get(props["type"], "enum").([]any); !slices.Contains(enum, any("library")) {
		t.Errorf("type enum no longer has library: %v", enum)
	}
	if mx, _ := get(props["requestedValues"], "maxItems").(float64); mx != 0 && int(mx) < MaxRequestValues {
		t.Errorf("the API takes %v values per request, echoreq sends up to %d", mx, MaxRequestValues)
	}
	if get(s.op(t, "post", "/api/v2/requests"), "responses", "400") == nil {
		t.Error("POST /requests no longer documents a 400 (invalidItems)")
	}
}

func TestSpecResponsesMatchTheStructsWeDecode(t *testing.T) {
	s := loadSpec(t)

	s.checkStruct(t, s.schema(get(s.responseSchema(t, "get", "/api/v2/requests", "200"), "items")), RequestItem{})

	created := s.responseSchema(t, "post", "/api/v2/requests", "201")
	s.checkStruct(t, created, struct {
		ID int `json:"id"`
	}{})

	st := s.responseSchema(t, "get", "/api/v2/requests/status/{requestId}", "200")
	s.checkStruct(t, st, RequestStatus{})
	s.checkStruct(t, s.schema(get(st, "properties", "items", "items")), StatusItem{})

	verr := s.schema(get(s.op(t, "post", "/api/v2/requests"), "responses", "400", "content", "application/json", "schema"))
	s.checkStruct(t, s.schema(get(verr, "properties", "invalidItems", "items")), InvalidItem{})
	s.checkStruct(t, verr, struct {
		Message string `json:"message"`
	}{})

	s.checkStruct(t, s.responseSchema(t, "get", "/api/v2/auth/token", "200"), struct {
		Token string `json:"token"`
	}{})

	// the anonymous struct Package decodes into
	s.checkStruct(t, s.responseSchema(t, "get", "/api/v2/packages/{source}/{name}", "200"), struct {
		Name                string `json:"name"`
		Source              string `json:"source"`
		IsVetted            bool   `json:"isVetted"`
		IsEchoBuilt         bool   `json:"isEchoBuilt"`
		HasMaliciousHistory bool   `json:"hasMaliciousHistory"`
	}{})
	pk := s.responseSchema(t, "get", "/api/v2/packages/{source}/{name}", "200")
	if typ := get(pk, "properties", "latestPatchedVersion", "type"); typ != "array" && typ != "string" {
		t.Errorf("latestPatchedVersion is now %v; firstString handles a string or an array", typ)
	}

	s.checkStruct(t, s.responseSchema(t, "get", "/api/v2/auth/me", "200"), Me{})
	if get(s.op(t, "get", "/api/v2/auth/me"), "responses", "403") == nil {
		t.Error("auth/me no longer documents a 403 for organization keys; Whoami relies on it")
	}

	// versions
	vp := s.responseSchema(t, "get", "/api/v2/packages/{source}/{name}/versions", "200")
	s.checkStruct(t, vp, versionsPage{})
	s.checkStruct(t, s.schema(get(vp, "properties", "data", "items")), versionRow{})
	s.checkStruct(t, s.schema(get(vp, "properties", "pagination")), struct {
		TotalItems int `json:"totalItems"`
	}{})
	for _, q := range []string{"search", "version", "pageSize"} {
		found := false
		ps, _ := get(s.op(t, "get", "/api/v2/packages/{source}/{name}/versions"), "parameters").([]any)
		for _, p := range ps {
			if get(p, "name") == q {
				found = true
			}
		}
		if !found {
			t.Errorf("versions no longer takes the %q query parameter", q)
		}
	}
}
