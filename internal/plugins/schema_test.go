package plugins

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const minimalPlugin = `apiVersion: husky/v1
kind: Plugin
metadata: {name: scan, displayName: Scan, version: 1.0.0}
runtime: {command: [scan], imageId: tool, timeoutSeconds: 1, cpuMillis: 10, memoryMiB: 16, scratchMiB: 2}
inputs: {source: none, artifacts: optional}
completion: {successExitCodes: [0, 255]}
`

func TestSchemaNormalization(t *testing.T) {
	d, err := schema(minimalPlugin)
	want := object{"apiVersion": "husky/v1", "kind": "Plugin", "metadata": object{"name": "scan", "displayName": "Scan", "version": "1.0.0"},
		"runtime":    object{"command": []any{"scan"}, "imageId": "tool", "timeoutSeconds": 1.0, "cpuMillis": 10.0, "memoryMiB": 16.0, "scratchMiB": 2.0},
		"inputs":     object{"source": "none", "artifacts": "optional", "upstream": []any{}},
		"completion": object{"successExitCodes": []any{0.0, 255.0}}, "parameters": object{}, "connections": []any{}, "outputs": []any{}}
	if err != nil || !reflect.DeepEqual(d, want) {
		t.Fatalf("%#v: %v", d, err)
	}
	for _, limit := range []struct {
		name     string
		min, max int
	}{{"cpuMillis", 10, 4000}, {"memoryMiB", 16, 4096}, {"scratchMiB", 2, 1024}, {"timeoutSeconds", 1, 3600}} {
		for _, n := range []int{0, limit.min - 1, limit.max, limit.max + 1} {
			field := func(v int) string { return fmt.Sprintf("%s: %d", limit.name, v) }
			raw := strings.Replace(minimalPlugin, field(limit.min), field(n), 1)
			var want error
			if n != limit.max {
				want = invalid("invalid_limit_" + limit.name)
			}
			if _, err := schema(raw); err != want {
				t.Errorf("%s: %v, want %v", field(n), err, want)
			}
		}
	}
}

func TestSchemaStages(t *testing.T) {
	const port = "{name: report, path: file, required: false, mediaType: text}"
	const param = "parameters: {score: {type: integer, label: Score, min: 0, default: 0, overridable: false}}"
	const arg = "'${parameters.score}'"
	for _, tc := range []struct{ old, new, extra, code string }{
		{"Plugin", "Other", "---\n{}", "invalid_yaml"},
		{"Scan", "''", "unknown: true", "invalid_schema"},
		{"Scan", "''", "outputs: null", "invalid_metadata"},
		{"[scan]", "[]", "outputs: null", "invalid_runtime"},
		{"optional", "bad", "outputs: null", "invalid_inputs"},
		{"optional", "optional, upstream: null", "outputs: null", "invalid_outputs"},
		{"optional", "optional, upstream: null", "connections: null", "invalid_connections"},
		{"optional", "optional, upstream: null", "connections: [{}]", "invalid_inputs"},
		{"[scan]", "[scan], args: null", "connections: [{}]", "invalid_connection"},
		{"optional", "optional, upstream: [" + port + "," + port + "]", "", "invalid_port"},
		{"[scan]", "[scan], args: null", "outputs: [" + port + "," + port + "]", "invalid_port"},
		{"[scan]", "[scan], args: null", "parameters: null", "invalid_parameters"},
		{"[scan]", "[scan], args: null", strings.Replace(param, "default: 0", "default: -1", 1), "invalid_parameter_score"},
		{"[scan]", "[scan], args: null", "", "invalid_args"},
		{"[scan]", "[scan, 0]", "", "invalid_command"},
		{"[scan]", "[" + arg + "]", param, "invalid_placeholder"},
		{"[scan]", "[scan, " + arg + "]", "", "invalid_placeholder"},
		{"[scan]", "[scan, 'x${parameters.score}']", param, "invalid_placeholder"},
		{"[scan]", "[scan], args: [" + arg + "]", param, ""},
		{"[0, 255]", "[]", "", "invalid_completion"},
		{"[0, 255]", "[-1], resultFile: file", "", "invalid_exit_code"},
		{"[0, 255]", "[256]", "", "invalid_exit_code"},
		{"[0, 255]", "[0], resultFile: file", "", "invalid_check"},
	} {
		raw := strings.Replace(minimalPlugin, tc.old, tc.new, 1) + tc.extra
		d, err := schema(raw)
		var want error
		if tc.code != "" {
			want = invalid(tc.code)
		}
		if err != want || (d == nil) != (want != nil) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}
