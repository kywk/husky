// Package contractsample 由實際的 Go 回應型別產生樣本，供前端型別檢查比對欄位。
// 只供各套件的測試使用。
package contractsample

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
)

const updateEnv = "HUSKY_UPDATE_CONTRACTS"

// Sample 對應一個 API 回應。TSType 內引用的型別須列在 Check 的 imports。
type Sample struct {
	Name   string
	TSType string
	Value  any
}

// Values 指定型別檢查需要的合法值，鍵為「Go 型別名稱.欄位名稱」。
type Values map[string]string

var enums = map[reflect.Type]string{
	reflect.TypeFor[domain.Environment]():      string(domain.EnvDEV),
	reflect.TypeFor[domain.ListKind]():         string(domain.ListLocal),
	reflect.TypeFor[domain.RunStatus]():        string(domain.RunQueued),
	reflect.TypeFor[domain.MergeStepKind]():    string(domain.StepCard),
	reflect.TypeFor[domain.MergeStepStatus]():  string(domain.StepPending),
	reflect.TypeFor[domain.DeploymentStatus](): string(domain.DeploymentPending),
	reflect.TypeFor[domain.EnvironmentState](): "empty",
	reflect.TypeFor[domain.TriggerMode]():      string(domain.TriggerManual),
	reflect.TypeFor[domain.ReleasePriority]():  string(domain.PriorityHotfix),
}

// Of 回傳所有欄位（含 omitempty）皆有值的 T，讓每個 JSON 欄位名稱都出現在樣本中。
func Of[T any](values ...Values) T {
	var result T
	merged := Values{}
	for _, set := range values {
		for key, value := range set {
			merged[key] = value
		}
	}
	fill(reflect.ValueOf(&result).Elem(), merged, "", map[reflect.Type]int{})
	return result
}

func fill(v reflect.Value, values Values, field string, seen map[reflect.Type]int) {
	t := v.Type()
	if t == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
		return
	}
	if t == reflect.TypeFor[json.RawMessage]() {
		v.SetBytes([]byte(`{}`))
		return
	}
	switch v.Kind() {
	case reflect.String:
		value, ok := values[field]
		if !ok {
			value, ok = enums[t]
		}
		if !ok {
			value = "sample"
		}
		v.SetString(value)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1)
	case reflect.Pointer:
		if seen[t.Elem()] > 1 {
			return
		}
		v.Set(reflect.New(t.Elem()))
		fill(v.Elem(), values, field, seen)
	case reflect.Slice:
		if seen[t.Elem()] > 1 {
			return
		}
		v.Set(reflect.MakeSlice(t, 1, 1))
		fill(v.Index(0), values, field, seen)
	case reflect.Array:
		for i := range v.Len() {
			fill(v.Index(i), values, field, seen)
		}
	case reflect.Map:
		key, item := reflect.New(t.Key()).Elem(), reflect.New(t.Elem()).Elem()
		fill(key, values, field, seen)
		fill(item, values, field, seen)
		v.Set(reflect.MakeMap(t))
		v.SetMapIndex(key, item)
	case reflect.Struct:
		seen[t]++
		defer func() { seen[t]-- }()
		for i := range v.NumField() {
			info := t.Field(i)
			if (info.IsExported() || info.Anonymous) && info.Tag.Get("json") != "-" {
				if info.Anonymous && info.Type.Kind() == reflect.Struct || v.Field(i).CanSet() {
					fill(v.Field(i), values, t.Name()+"."+info.Name, seen)
				}
			}
		}
	}
}

// Check 比對 web/tests/contracts/<name>.gen.ts；設定 HUSKY_UPDATE_CONTRACTS=1 時改寫檔案。
// 測試須位於 internal/<套件>。imports 的鍵是 web/src 下的模組名稱。
func Check(t *testing.T, name string, imports map[string][]string, samples []Sample) {
	t.Helper()
	var out bytes.Buffer
	fmt.Fprintf(&out, "// 由 internal/%s 的 Go 測試產生，請勿手改。\n", name)
	fmt.Fprintf(&out, "// 更新：%s=1 go test ./internal/%s -run APIContract，再執行 npm run typecheck。\n", updateEnv, name)
	modules := make([]string, 0, len(imports))
	for module := range imports {
		modules = append(modules, module)
	}
	slices.Sort(modules)
	for _, module := range modules {
		fmt.Fprintf(&out, "import type { %s } from '../../src/%s'\n", strings.Join(imports[module], ", "), module)
	}
	for _, sample := range samples {
		data, err := json.MarshalIndent(sample.Value, "", "  ")
		if err != nil {
			t.Fatalf("%s: %v", sample.Name, err)
		}
		fmt.Fprintf(&out, "\nexport const %s = %s satisfies %s\n", sample.Name, data, sample.TSType)
	}

	path := filepath.Join("..", "..", "web", "tests", "contracts", name+".gen.ts")
	if os.Getenv(updateEnv) == "1" {
		if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("讀取契約樣本失敗，請以 %s=1 產生：%v", updateEnv, err)
	}
	if bytes.Equal(current, out.Bytes()) {
		return
	}
	want, got := strings.Split(string(current), "\n"), strings.Split(out.String(), "\n")
	line := 0
	for line < len(want) && line < len(got) && want[line] == got[line] {
		line++
	}
	at := func(lines []string) string {
		if line < len(lines) {
			return strings.TrimSpace(lines[line])
		}
		return "（檔案結尾）"
	}
	t.Fatalf("API 回應與契約樣本不一致（%s 第 %d 行）\n  樣本：%s\n  現況：%s\n請以 %s=1 更新樣本，並讓前端型別通過 npm run typecheck。",
		path, line+1, at(want), at(got), updateEnv)
}
