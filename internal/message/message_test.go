package message

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

func TestWithKeepsTheDefinition(t *testing.T) {
	sit := UpstreamBusy.With("target", "SIT")
	if sit.Reason != "等待 SIT" || sit.ReasonCode != "upstream_busy" || sit.ReasonParams["target"] != "SIT" {
		t.Fatalf("message = %+v", sit)
	}
	if uat := sit.With("other", "x"); uat.ReasonParams["target"] != "SIT" || len(sit.ReasonParams) != 1 {
		t.Fatalf("params are shared: %+v %+v", sit, uat)
	}
	if UpstreamBusy.Reason != "等待 {target}" || UpstreamBusy.ReasonParams != nil {
		t.Fatalf("definition changed: %+v", UpstreamBusy)
	}
	data, _ := json.Marshal(struct{ Message }{})
	if string(data) != "{}" {
		t.Fatalf("empty message = %s", data)
	}
}

func TestInTarget(t *testing.T) {
	m := InTarget(`"uat"`, CIPathInvalid.With("path", `"/x"`))
	if m.Reason != `部署目標 "uat"：產物路徑 "/x" 須為 repo 相對檔案路徑` || m.ReasonCode != "target_ci_path_invalid" ||
		m.ReasonParams["target"] != `"uat"` || m.ReasonParams["path"] != `"/x"` {
		t.Fatalf("message = %+v", m)
	}
}

func TestCodesAreIdentifiers(t *testing.T) {
	pattern := regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	for _, code := range Codes() {
		if !pattern.MatchString(code) {
			t.Errorf("code %q", code)
		}
	}
}

// 代碼清單供前端檢查英文語言包，更新方式與契約樣本相同。
func TestCodesAPIContract(t *testing.T) {
	const path = "../../web/tests/contracts/server-codes.json"
	data, err := json.MarshalIndent(Codes(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if os.Getenv("HUSKY_UPDATE_CONTRACTS") == "1" {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != string(data) {
		t.Fatal("代碼清單與程式不一致，請以 HUSKY_UPDATE_CONTRACTS=1 更新，並補上 web/locales/*/server.json 的譯文。")
	}
}

// 送到介面的句子只能寫在 catalog.go，避免新增句子時漏掉代碼。
func TestChineseTextHasCodes(t *testing.T) {
	excluded := map[string]string{
		"message/catalog.go": "代碼定義處", "webhooks/chat.go": "聊天室通知，不經過介面",
		"metrics": "監控指標說明", "contractsample": "測試工具", "secrets/secrets.go": "內部錯誤，由 server.WriteError 換成固定句",
	}
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := filepath.ToSlash(strings.TrimPrefix(path, ".."+string(filepath.Separator)))
		if excluded[name] != "" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if ok && literal.Kind == token.STRING && !strings.HasPrefix(literal.Value, "`") &&
				strings.ContainsFunc(literal.Value, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				t.Errorf("%s: %s", set.Position(literal.Pos()), literal.Value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
