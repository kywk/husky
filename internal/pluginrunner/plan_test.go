package pluginrunner

import (
	"strings"
	"testing"
)

func validPlan() Plan {
	image := "registry.example.test/scan@sha256:" + strings.Repeat("a", 64)
	limits := func(id string) Step {
		return Step{ID: id, Enabled: true, Image: image, Command: []string{"run"}, TimeoutSeconds: 60, CPUMillis: 500, MemoryMiB: 128, ScratchMiB: 16}
	}
	scan, report := limits("scan"), limits("report")
	scan.Args = []string{"${parameters.threshold}"}
	scan.Parameters = map[string]any{"threshold": 80}
	scan.ResultFile = "out/result.json"
	scan.Check = &Check{Metric: "score", Operator: "gte", Parameter: "threshold"}
	scan.Outputs = []Output{{Name: "sarif", Path: "out/scan.sarif", MediaType: "application/json"}}
	report.Source, report.Artifacts, report.OnError = "required", "optional", "continue"
	report.Bindings = []Binding{{Input: "findings", StepID: "scan", Output: "sarif", MediaType: "application/json"}}
	report.Connections = []Connection{{Action: "notify", Alias: "team"}}
	report.SuccessExitCodes = []int{0, 255}
	return Plan{Groups: [][]Step{{scan}, {report}}}
}

// 計畫由 API 送達 Runner，任何欄位超出允許範圍都須在建立容器前拒絕。
func TestValidatePlan(t *testing.T) {
	if err := validate(validPlan()); err != nil {
		t.Fatalf("valid plan: %v", err)
	}
	const manifest, binding = "invalid_manifest", "invalid_binding"
	for name, test := range map[string]struct {
		change func(p *Plan, scan, report *Step)
		want   string
	}{
		"empty plan":            {func(p *Plan, _, _ *Step) { p.Groups = nil }, manifest},
		"missing id":            {func(_ *Plan, s, _ *Step) { s.ID = "" }, manifest},
		"duplicate id":          {func(_ *Plan, _, r *Step) { r.ID = "scan" }, manifest},
		"mutable image":         {func(_ *Plan, s, _ *Step) { s.Image = "registry.example.test/scan:latest" }, manifest},
		"timeout below":         {func(_ *Plan, s, _ *Step) { s.TimeoutSeconds = 0 }, manifest},
		"timeout above":         {func(_ *Plan, s, _ *Step) { s.TimeoutSeconds = 3601 }, manifest},
		"cpu below":             {func(_ *Plan, s, _ *Step) { s.CPUMillis = 9 }, manifest},
		"cpu above":             {func(_ *Plan, s, _ *Step) { s.CPUMillis = 4001 }, manifest},
		"memory below":          {func(_ *Plan, s, _ *Step) { s.MemoryMiB = 15 }, manifest},
		"memory above":          {func(_ *Plan, s, _ *Step) { s.MemoryMiB = 4097 }, manifest},
		"scratch below":         {func(_ *Plan, s, _ *Step) { s.ScratchMiB = 1 }, manifest},
		"scratch above":         {func(_ *Plan, s, _ *Step) { s.ScratchMiB = 1025 }, manifest},
		"no command":            {func(_ *Plan, s, _ *Step) { s.Command = nil }, manifest},
		"templated executable":  {func(_ *Plan, s, _ *Step) { s.Command = []string{"${parameters.threshold}"} }, manifest},
		"partial template":      {func(_ *Plan, s, _ *Step) { s.Args = []string{"--min=${parameters.threshold}"} }, manifest},
		"source mode":           {func(_ *Plan, s, _ *Step) { s.Source = "write" }, manifest},
		"artifact mode":         {func(_ *Plan, s, _ *Step) { s.Artifacts = "write" }, manifest},
		"error policy":          {func(_ *Plan, s, _ *Step) { s.OnError = "ignore" }, manifest},
		"exit code":             {func(_ *Plan, s, _ *Step) { s.SuccessExitCodes = []int{256} }, manifest},
		"result escapes":        {func(_ *Plan, s, _ *Step) { s.ResultFile = "../result.json" }, manifest},
		"check without result":  {func(_ *Plan, s, _ *Step) { s.ResultFile = "" }, manifest},
		"check operator":        {func(_ *Plan, s, _ *Step) { s.Check.Operator = "lt" }, manifest},
		"check not numeric":     {func(_ *Plan, s, _ *Step) { s.Args, s.Parameters = nil, map[string]any{"threshold": "80"} }, manifest},
		"output escapes":        {func(_ *Plan, s, _ *Step) { s.Outputs[0].Path = ".git/config" }, manifest},
		"output media":          {func(_ *Plan, s, _ *Step) { s.Outputs[0].MediaType = "" }, manifest},
		"duplicate output":      {func(_ *Plan, s, _ *Step) { s.Outputs = append(s.Outputs, s.Outputs[0]) }, manifest},
		"unknown binding":       {func(_ *Plan, _, r *Step) { r.Bindings[0].Output = "other" }, binding},
		"binding media":         {func(_ *Plan, _, r *Step) { r.Bindings[0].MediaType = "text/plain" }, binding},
		"duplicate binding":     {func(_ *Plan, _, r *Step) { r.Bindings = append(r.Bindings, r.Bindings[0]) }, binding},
		"binding name":          {func(_ *Plan, _, r *Step) { r.Bindings[0].Input = "../x" }, binding},
		"binding to disabled":   {func(_ *Plan, s, _ *Step) { s.Enabled = false }, binding},
		"binding in same group": {func(p *Plan, s, r *Step) { p.Groups = [][]Step{{*s, *r}} }, binding},
		"duplicate connection":  {func(_ *Plan, _, r *Step) { r.Connections = append(r.Connections, r.Connections[0]) }, manifest},
		"connection alias":      {func(_ *Plan, _, r *Step) { r.Connections[0].Alias = "a/b" }, manifest},
	} {
		t.Run(name, func(t *testing.T) {
			plan := validPlan()
			test.change(&plan, &plan.Groups[0][0], &plan.Groups[1][0])
			if err := validate(plan); err == nil || err.Error() != test.want {
				t.Fatalf("got %v, want %s", err, test.want)
			}
		})
	}
	// 停用的步驟不執行，不檢查其設定，但識別碼仍須唯一。
	plan := validPlan()
	plan.Groups[1][0] = Step{ID: "report"}
	if err := validate(plan); err != nil {
		t.Fatalf("disabled step: %v", err)
	}
}
