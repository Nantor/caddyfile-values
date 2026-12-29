package caddyfilevalues

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
)

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func adapt(t *testing.T, dir, body string) []byte {
	t.Helper()
	a := caddyconfig.GetAdapter(Name)
	if a == nil {
		t.Fatal("adapter not registered")
	}
	result, warnings, err := a.Adapt([]byte(body), map[string]any{"filename": filepath.Join(dir, "Caddyfile")})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if !json.Valid(result) {
		t.Fatalf("invalid adapted JSON: %s", result)
	}
	return result
}

func TestExample(t *testing.T) {
	body, err := os.ReadFile("example/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	result := adapt(t, "example", string(body))
	for _, want := range []string{`":8080"`, `"Service is healthy"`, `"127.0.0.1:9000"`, `"/healthz"`} {
		if !bytes.Contains(result, []byte(want)) {
			t.Errorf("missing %s in %s", want, result)
		}
	}
	if bytes.Contains(result, []byte(refStart)) {
		t.Fatalf("unexpanded reference in %s", result)
	}
}

func TestImportsAndQuotedStrings(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "data.yaml", `message: 'hello "team" # 1'`)
	writeFile(t, dir, "data.json", `{"a/b":{"~key":201}}`)
	writeFile(t, dir, "snippets/health.caddy", "respond /healthz \"Status: {value:data.yaml@/message}\" {value:data.json@/a~1b/~0key}\n")
	body := "# {value:missing.json@/ignore-this-comment}\nhttp://localhost:8080 {\n\timport snippets/health.caddy\n}\n"
	got := adapt(t, dir, body)
	plain := "http://localhost:8080 {\n\trespond /healthz \"Status: hello \\\"team\\\" # 1\" 201\n}\n"
	want, _, err := caddyconfig.GetAdapter("caddyfile").Adapt([]byte(plain), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("imported token differs from equivalent literal config\ngot  %s\nwant %s", got, want)
	}
}

func TestEscapedReferences(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "data.yml", "name: |-\n  site\n")
	line := "respond \"{!value: 1} {!value:data.yml@/name} {!!value:x} {value:data.yml@/name}\"\n"
	writeFile(t, dir, "escaped.caddy", line)
	writeFile(t, dir, "nested.caddy", "import escaped.caddy\n")
	plain := "http://localhost:8080 {\n\trespond \"{value: 1} {value:data.yml@/name} {!value:x} site\"\n}\n"
	want, _, err := caddyconfig.GetAdapter("caddyfile").Adapt([]byte(plain), nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"main file":     "http://localhost:8080 {\n\t" + line + "}\n",
		"imported file": "http://localhost:8080 {\n\timport escaped.caddy\n}\n",
		"nested import": "http://localhost:8080 {\n\timport nested.caddy\n}\n",
		"snippet":       "(escaped) {\n\t" + line + "}\n\nhttp://localhost:8080 {\n\timport escaped\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := adapt(t, dir, body); !bytes.Equal(got, want) {
				t.Errorf("escaped references differ from equivalent literal config\ngot  %s\nwant %s", got, want)
			}
		})
	}
}

func TestBackslashBeforeReference(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "data.json", `{"name":"site"}`)
	writeFile(t, dir, "path.caddy", "respond \""+`C:\\{value:data.json@/name}`+"\"\n")
	for name, body := range map[string]string{
		"main file":     "http://localhost:8080 {\n\trespond \"" + `C:\{value:data.json@/name}` + "\"\n}\n",
		"imported file": "http://localhost:8080 {\n\timport path.caddy\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := adapt(t, dir, body); !bytes.Contains(got, []byte(`"C:\\site"`)) {
				t.Errorf(`missing "C:\\site" in %s`, got)
			}
		})
	}
}

func TestSiteAddresses(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "site.json", `{"port":8080,"host":"http://{env.APP_DOMAIN}","two":"a.test, b.test","spaced":"a.test b.test","empty":"","brace":"{"}`)
	block := " {\n\trespond hi\n}\n"
	want, _, err := caddyconfig.GetAdapter("caddyfile").Adapt([]byte("http://{env.APP_DOMAIN}:8080"+block), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"http://{env.APP_DOMAIN}:{value:site.json@/port}", "{value:site.json@/host}:8080"} {
		if got := adapt(t, dir, key+block); !bytes.Equal(got, want) {
			t.Errorf("%s differs from the equivalent literal address\ngot  %s\nwant %s", key, got, want)
		}
	}
	filename := filepath.Join(dir, "Caddyfile")
	for pointer, want := range map[string]string{
		"/two":    "without spaces or commas",
		"/spaced": "without spaces or commas",
		"/empty":  "without spaces or commas",
		"/brace":  "quote the reference",
	} {
		_, _, err := (Adapter{}).Adapt([]byte("{value:site.json@"+pointer+"}"+block), map[string]any{"filename": filename})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v; want %q", pointer, err, want)
		}
	}
}

func TestNamedRouteName(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "routes.json", `{"route":"my route {x}"}`)
	config := func(name string) string {
		return "\"&(" + name + ")\" {\n\trespond hi\n}\n\nhttp://localhost:8080 {\n\tinvoke \"" + name + "\"\n}\n"
	}
	want, _, err := caddyconfig.GetAdapter("caddyfile").Adapt([]byte(config("my route {x}")), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := adapt(t, dir, config("{value:routes.json@/route}")); !bytes.Equal(got, want) {
		t.Errorf("named route differs from equivalent literal config\ngot  %s\nwant %s", got, want)
	}
}

func TestValuesAreReread(t *testing.T) {
	dir := t.TempDir()
	body := "http://localhost:8080 {\n\trespond \"{value:message.json@}\"\n}\n"
	for _, message := range []string{"first message", "second message"} {
		writeFile(t, dir, "message.json", `"`+message+`"`)
		if result := adapt(t, dir, body); !strings.Contains(string(result), message) {
			t.Errorf("missing %q in %s", message, result)
		}
	}
}

func TestExplicitYAMLScalars(t *testing.T) {
	for _, tag := range []string{"!!int", "!!float", "!!timestamp", "!!null"} {
		_, err := decodeYAML([]byte("ok: true\nbad: " + tag + " hello\n"))
		if err == nil || !strings.Contains(err.Error(), "YAML line 2: invalid "+tag) {
			t.Errorf("%s hello: expected a line-specific validation error, got %v", tag, err)
		}
	}
	for input, want := range map[string]any{
		"!!int 9_007_199_254_740_993": scalar("9_007_199_254_740_993"),
		"!!float '1.20e+3'":           scalar("1.20e+3"),
		"!!timestamp 2024-02-29":      scalar("2024-02-29"),
		"!!null ~":                    nil,
	} {
		if got, err := decodeYAML([]byte(input)); err != nil || got != want {
			t.Errorf("%s: got %v, %v; want %v", input, got, err, want)
		}
	}
}

func TestLookupErrors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "data.json", `{"nested":{},"arr":["only"],"multi":"a\nb","nil":null}`)
	writeFile(t, dir, "duplicate.json", `{"a":1,"a":2}`)
	writeFile(t, dir, "duplicate.yml", "a: 1\na: 2\n")
	writeFile(t, dir, "multi.yml", "a: 1\n---\na: 2\n")
	writeFile(t, dir, "block.yml", "a: |\n  one line\nb: |\n  two\n  lines\n")
	writeFile(t, dir, "non-regular.json/child", "example")
	cases := []struct {
		ref  string
		want string
	}{
		{"{value:data.json@/missing}", "not found"},
		{"{value:data.json@/nested}", "expected a string, number or boolean"},
		{"{value:data.json@/nil}", "expected a string, number or boolean"},
		{"{value:data.json@/arr/1}", "out of range"},
		{"{value:data.json@/arr/00}", "not a zero-based array index"},
		{"{value:data.json@/~2}", "invalid JSON Pointer escape"},
		{"{value:data.json@/multi}", "must be single-line"},
		{"{value:block.yml@/a}", "use |- or >- instead"},
		{"{value:block.yml@/b}", "without control characters"},
		{"{value: 1}", "write {!value: for literal text"},
		{"{value:../data.json@/nested}", "relative path"},
		{"{value:/data.json@/nested}", "relative path"},
		{"{value:data.txt@/a}", "expected a .json, .yaml or .yml file"},
		{"{value:missing.json@/a}", "missing.json"},
		{"{value:non-regular.json@/a}", "not a regular data file"},
		{"{value:duplicate.json@/a}", "duplicate key"},
		{"{value:duplicate.yml@/a}", "duplicate key"},
		{"{value:multi.yml@/a}", "exactly one YAML document"},
		{"{value:data.json}", "followed by @"},
		{"{value:data.json@/nested", "expected {value:"},
	}
	filename := filepath.Join(dir, "Caddyfile")
	for _, tc := range cases {
		t.Run(tc.ref, func(t *testing.T) {
			body := "http://localhost:8080 {\n\trespond \"" + tc.ref + "\"\n}\n"
			_, _, err := (Adapter{}).Adapt([]byte(body), map[string]any{"filename": filename})
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "Caddyfile:2:") {
				t.Fatalf("error = %v; want %q and source line", err, tc.want)
			}
		})
	}
}

func TestReferencesRequireFilename(t *testing.T) {
	body := []byte("http://localhost:8080 {\n\trespond {value:settings.yml@/response}\n}\n")
	for _, opts := range []map[string]any{nil, {"filename": "-"}} {
		_, _, err := (Adapter{}).Adapt(body, opts)
		if err == nil || !strings.Contains(err.Error(), "a named Caddyfile is required") {
			t.Fatalf("error = %v; expected missing filename error", err)
		}
	}
}

func TestSymlinkEscapeRejected(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	writeFile(t, outside, "outside.json", `"outside value"`)
	if err := os.Symlink(filepath.Join(outside, "outside.json"), filepath.Join(dir, "link.json")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	body := []byte("http://localhost:8080 {\n\trespond {value:link.json@}\n}\n")
	if _, _, err := (Adapter{}).Adapt(body, map[string]any{"filename": filepath.Join(dir, "Caddyfile")}); err == nil {
		t.Fatal("reference to a symlink outside the data root unexpectedly succeeded")
	}
}

func TestNumericPrecisionAndMultipleReferences(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "numbers.json", `{"number":9007199254740993,"@enabled":true}`)
	body := "http://localhost:8080 {\n\trespond \"number={value:numbers.json@/number}; enabled={value:./numbers.json@/@enabled}\"\n}\n"
	if result := adapt(t, dir, body); !strings.Contains(string(result), "number=9007199254740993; enabled=true") {
		t.Errorf("wrong expanded values in %s", result)
	}
}
