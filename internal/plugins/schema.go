package plugins

import (
	"encoding/json"
	"gopkg.in/yaml.v3"
	"io"
	"io/fs"
	"regexp"
	"strings"
)

var identifier = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,100}$")
var semver = regexp.MustCompile("^[0-9]+[.][0-9]+[.][0-9]+$")

func one(v any, allowed ...string) bool {
	for _, x := range allowed {
		if v == x {
			return true
		}
	}
	return false
}
func fields(d object, names string) bool {
	if d == nil {
		return false
	}
	for k := range d {
		if !strings.Contains(" "+names+" ", " "+k+" ") || strings.Contains(k, " ") {
			return false
		}
	}
	return true
}
func plain(n *yaml.Node, depth int) bool {
	if depth > 16 || n.Kind == yaml.AliasNode || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	for i, c := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && c.Tag != "!!str" {
			return false
		}
		if !plain(c, depth+1) {
			return false
		}
	}
	return true
}
func schema(raw string) (object, error) {
	d, err := decodePlugin(raw)
	if err != nil {
		return nil, err
	}
	r := obj(d["runtime"])
	if err := validatePluginRuntime(obj(d["metadata"]), r); err != nil {
		return nil, err
	}
	if err := normalizePluginPorts(d); err != nil {
		return nil, err
	}
	params, err := normalizePluginParameters(d)
	if err != nil {
		return nil, err
	}
	if err := validatePluginCommand(r, params); err != nil {
		return nil, err
	}
	if err := validatePluginCompletion(obj(d["completion"]), params); err != nil {
		return nil, err
	}
	return d, nil
}

func decodePlugin(raw string) (object, error) {
	dec := yaml.NewDecoder(strings.NewReader(raw))
	var n, next yaml.Node
	var d object
	if dec.Decode(&n) != nil || !plain(&n, 0) || n.Decode(&d) != nil || dec.Decode(&next) != io.EOF {
		return nil, invalid("invalid_yaml")
	}
	b, e := json.Marshal(d)
	if e != nil {
		return nil, invalid("invalid_yaml")
	}
	d = nil
	if json.Unmarshal(b, &d) != nil || !fields(d, "apiVersion kind metadata runtime inputs parameters completion outputs connections") || d["apiVersion"] != "husky/v1" || d["kind"] != "Plugin" {
		return nil, invalid("invalid_schema")
	}
	return d, nil
}

func validatePluginRuntime(m, r object) error {
	if !fields(m, "name displayName category version description") || !identifier.MatchString(text(m["name"])) || !semver.MatchString(text(m["version"])) || text(m["displayName"]) == "" {
		return invalid("invalid_metadata")
	}
	if !fields(r, "imageId command args timeoutSeconds cpuMillis memoryMiB scratchMiB") || text(r["imageId"]) == "" || len(array(r["command"])) == 0 {
		return invalid("invalid_runtime")
	}
	for k, max := range map[string]int{"timeoutSeconds": 3600, "cpuMillis": 4000, "memoryMiB": 4096, "scratchMiB": 1024} {
		if number(r[k]) < map[string]int{"cpuMillis": 10, "memoryMiB": 16, "scratchMiB": 2, "timeoutSeconds": 1}[k] || number(r[k]) > max {
			return invalid("invalid_limit_" + k)
		}
	}
	return nil
}

func normalizePluginPorts(d object) error {
	i := obj(d["inputs"])
	if !fields(i, "source artifacts upstream") || !one(i["source"], "required", "optional", "none") || !one(i["artifacts"], "required", "optional", "none") {
		return invalid("invalid_inputs")
	}
	for _, key := range []string{"outputs", "connections"} {
		if _, ok := d[key]; !ok {
			d[key] = []any{}
		}
		if array(d[key]) == nil {
			return invalid("invalid_" + key)
		}
	}
	if _, ok := i["upstream"]; !ok {
		i["upstream"] = []any{}
	}
	if array(i["upstream"]) == nil {
		return invalid("invalid_inputs")
	}
	for _, v := range array(d["connections"]) {
		x := obj(v)
		if !fields(x, "alias action") || !identifier.MatchString(text(x["alias"])) || !identifier.MatchString(text(x["action"])) {
			return invalid("invalid_connection")
		}
	}
	for k, ports := range map[string][]any{"outputs": array(d["outputs"]), "inputs": array(i["upstream"])} {
		seen := map[string]bool{}
		for _, p := range ports {
			x := obj(p)
			name := text(x["name"])
			_, ok := x["required"].(bool)
			if !fields(x, "name path mediaType required") || !ok || !identifier.MatchString(name) || seen[name] || text(x["mediaType"]) == "" || k == "outputs" && !safePath(text(x["path"])) {
				return invalid("invalid_port")
			}
			seen[name] = true
		}
	}
	return nil
}

func normalizePluginParameters(d object) (object, error) {
	if _, ok := d["parameters"]; !ok {
		d["parameters"] = object{}
	}
	params := obj(d["parameters"])
	if params == nil {
		return nil, invalid("invalid_parameters")
	}
	for name, param := range params {
		x := obj(param)
		_, ok := x["overridable"].(bool)
		if !fields(x, "type label min max default choices overridable") || !ok || text(x["label"]) == "" || !identifier.MatchString(name) || !validValue(x, x["default"]) {
			return nil, invalid("invalid_parameter_" + name)
		}
	}
	return params, nil
}

func validatePluginCommand(r, params object) error {
	if _, exists := r["args"]; exists && array(r["args"]) == nil {
		return invalid("invalid_args")
	}
	for index, v := range append(array(r["command"]), array(r["args"])...) {
		arg, ok := v.(string)
		if !ok || arg == "" || strings.ContainsRune(arg, 0) {
			return invalid("invalid_command")
		}
		if strings.Contains(arg, "${") {
			name := strings.TrimSuffix(strings.TrimPrefix(arg, "${parameters."), "}")
			if index == 0 || params[name] == nil || arg != "${parameters."+name+"}" {
				return invalid("invalid_placeholder")
			}
		}
	}
	return nil
}

func validatePluginCompletion(c, params object) error {
	if !fields(c, "successExitCodes resultFile check") || len(array(c["successExitCodes"])) == 0 {
		return invalid("invalid_completion")
	}
	for _, exit := range array(c["successExitCodes"]) {
		if number(exit) < 0 || number(exit) > 255 {
			return invalid("invalid_exit_code")
		}
	}
	if c["check"] != nil || c["resultFile"] != nil {
		x := obj(c["check"])
		if !fields(x, "metric operator parameter") || x["metric"] != "score" || x["operator"] != "gte" || obj(params[text(x["parameter"])])["type"] != "integer" || !safePath(text(c["resultFile"])) {
			return invalid("invalid_check")
		}
	}
	return nil
}

func safePath(p string) bool { return p != "." && fs.ValidPath(p) && !strings.ContainsAny(p, "\\\x00") }
func validValue(p object, v any) bool {
	switch p["type"] {
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "integer":
		f, ok := v.(float64)
		if !ok || f != float64(int(f)) {
			return false
		}
		for _, k := range []string{"min", "max"} {
			if m, exists := p[k]; exists {
				n, ok := m.(float64)
				if !ok || k == "min" && f < n || k == "max" && f > n {
					return false
				}
			}
		}
		return true
	case "select":
		for _, opt := range array(p["choices"]) {
			if text(opt) != "" && text(opt) == text(v) {
				return true
			}
		}
	}
	return false
}
