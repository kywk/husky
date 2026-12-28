package pluginrunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	invalid = errors.New("invalid_manifest")
	nameRE  = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$")
	imageRE = regexp.MustCompile("^([a-z0-9][a-z0-9._:/-]*@)?sha256:[a-f0-9]{64}$")
	tokenRE = regexp.MustCompile(`^\$\{parameters\.([a-zA-Z0-9_.-]+)\}$`)
)

func safe(path string) bool {
	if !fs.ValidPath(path) || path == "." || len(path) > 1024 || strings.ContainsAny(path, "\\\x00") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func number(v any) (float64, bool) {
	switch v.(type) {
	case int, int64, float64, json.Number:
		n, e := strconv.ParseFloat(fmt.Sprint(v), 64)
		return n, e == nil && !math.IsInf(n, 0) && !math.IsNaN(n)
	}
	return 0, false
}

func argv(s Step) ([]string, error) {
	if len(s.Command) == 0 || s.Command[0] == "" {
		return nil, invalid
	}
	args := append(slices.Clone(s.Command), s.Args...)
	for i, a := range args {
		if strings.Contains(a, "${") {
			m := tokenRE.FindStringSubmatch(a)
			if i == 0 || m == nil {
				return nil, invalid
			}
			v := s.Parameters[m[1]]
			switch v.(type) {
			case bool, string:
				args[i] = fmt.Sprint(v)
			default:
				n, ok := number(v)
				if !ok || math.Trunc(n) != n || math.Abs(n) > 1<<53-1 {
					return nil, invalid
				}
				args[i] = strconv.FormatFloat(n, 'f', 0, 64)
			}
		}
		if strings.ContainsRune(args[i], 0) {
			return nil, invalid
		}
	}
	return args, nil
}

func validate(p Plan) error {
	outputs := map[string]map[string]string{} // 前面各組已啟用步驟的輸出與型別。
	ids := map[string]bool{}
	for _, group := range p.Groups {
		for _, s := range group {
			if s.ID == "" || ids[s.ID] {
				return invalid
			}
			ids[s.ID] = true
			if !s.Enabled {
				continue
			}
			if err := s.validate(); err != nil {
				return err
			}
			if err := s.validateBindings(outputs); err != nil {
				return err
			}
			if err := s.validateConnections(); err != nil {
				return err
			}
		}
		// 同組平行執行，整組檢查完才能供後面的組引用。
		for _, s := range group {
			if !s.Enabled {
				continue
			}
			media, err := s.outputMedia()
			if err != nil {
				return err
			}
			outputs[s.ID] = media
		}
	}
	if len(ids) == 0 {
		return invalid
	}
	return nil
}

func within(value, low, high int) bool { return low <= value && value <= high }

func (s Step) validate() error {
	if !imageRE.MatchString(s.Image) || !within(s.TimeoutSeconds, 1, 3600) || !within(s.CPUMillis, 10, 4000) ||
		!within(s.MemoryMiB, 16, 4096) || !within(s.ScratchMiB, 2, 1024) {
		return invalid
	}
	if _, err := argv(s); err != nil {
		return err
	}
	modes := []string{"", "none", "optional", "required"}
	if !slices.Contains(modes, s.Source) || !slices.Contains(modes, s.Artifacts) ||
		!slices.Contains([]string{"", "stop", "continue"}, s.OnError) ||
		slices.ContainsFunc(s.SuccessExitCodes, func(code int) bool { return !within(code, 0, 255) }) ||
		(s.ResultFile != "" && !safe(s.ResultFile)) {
		return invalid
	}
	if c := s.Check; c != nil {
		if _, ok := number(s.Parameters[c.Parameter]); !ok || c.Operator != "gte" || !nameRE.MatchString(c.Metric) || s.ResultFile == "" {
			return invalid
		}
	}
	return nil
}

func (s Step) validateBindings(outputs map[string]map[string]string) error {
	seen := map[string]bool{}
	for _, b := range s.Bindings {
		media, ok := outputs[b.StepID][b.Output]
		if !ok || media != b.MediaType || seen[b.Input] || !nameRE.MatchString(b.Input) {
			return errors.New("invalid_binding")
		}
		seen[b.Input] = true
	}
	return nil
}

func (s Step) validateConnections() error {
	seen := map[Connection]bool{}
	for _, c := range s.Connections {
		if seen[c] || !nameRE.MatchString(c.Action) || !nameRE.MatchString(c.Alias) {
			return invalid
		}
		seen[c] = true
	}
	return nil
}

func (s Step) outputMedia() (map[string]string, error) {
	media := map[string]string{}
	for _, o := range s.Outputs {
		if !safe(o.Path) || !nameRE.MatchString(o.Name) || o.MediaType == "" || media[o.Name] != "" {
			return nil, invalid
		}
		media[o.Name] = o.MediaType
	}
	return media, nil
}

type executor func(context.Context, Step, map[string][]File) StepResult

func (d Docker) Run(ctx context.Context, p Plan) (Result, error) {
	return d.run(ctx, p, d.execute)
}

func (d Docker) run(ctx context.Context, p Plan, exec executor) (Result, error) {
	if err := validate(p); err != nil {
		return Result{}, err
	}
	slots := make(chan struct{}, min(32, max(1, d.Parallelism)))
	if d.Parallelism == 0 {
		slots = make(chan struct{}, 4)
	}
	out := Result{Execution: "skipped"}
	prior := map[string]map[string]File{}
	stop := false
	rank := map[string]int{"skipped": 0, "succeeded": 1, "failed": 2, "timed_out": 2, "canceled": 3, "unknown": 4}
	for _, group := range p.Groups {
		rows := make([]StepResult, len(group))
		var wg sync.WaitGroup
		for i, s := range group {
			rows[i] = StepResult{ID: s.ID, Execution: "skipped"}
			if stop || !s.Enabled {
				continue
			}
			wg.Go(func() {
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
				case <-ctx.Done():
					rows[i].Execution = "canceled"
					return
				}
				if d.Gate != nil && d.Gate(ctx) != nil {
					rows[i].Execution = "canceled"
					return
				}
				rows[i] = d.step(ctx, p, s, prior, exec)
			})
		}
		wg.Wait()
		for i, r := range rows {
			if rank[r.Execution] > rank[out.Execution] {
				out.Execution = r.Execution
			}
			if r.Execution == "unknown" || r.Execution == "canceled" || rank[r.Execution] >= 2 && group[i].OnError == "stop" {
				stop = true
			}
			if r.Execution == "succeeded" {
				prior[r.ID] = r.Outputs
			}
			if r.Check == "advisory" || out.Check == "" {
				out.Check = r.Check
			}
		}
		out.Steps = append(out.Steps, rows...)
	}
	return out, nil
}

func (d Docker) step(ctx context.Context, p Plan, s Step, prior map[string]map[string]File, exec executor) StepResult {
	r := StepResult{ID: s.ID, Execution: "failed", Reason: "missing_input"}
	mounts := map[string][]File{}
	for _, in := range []struct {
		name, mode string
		files      []File
	}{{"source", s.Source, p.Source}, {"artifacts", s.Artifacts, p.Artifacts}} {
		if in.mode == "none" || in.mode == "" {
			continue
		}
		if len(in.files) == 0 {
			if in.mode == "required" {
				return r
			}
			r.Warnings = append(r.Warnings, in.name)
		}
		mounts[in.name] = in.files
	}
	for _, b := range s.Bindings {
		f, ok := prior[b.StepID][b.Output]
		if !ok {
			if b.Required {
				return r
			}
			r.Warnings = append(r.Warnings, b.Input)
			continue
		}
		f.Path = b.Input
		mounts["upstream"] = append(mounts["upstream"], f)
	}
	if len(s.Connections) > 0 && !p.DryRun && (!d.Proxy.ready() || p.WorkspaceID == "" || p.FamilyID == "" || p.AttemptID == "" || s.VersionID == "") {
		r.Reason = "proxy_unavailable"
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(s.TimeoutSeconds)*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		r.Execution = "canceled"
		r.Reason = ""
		return r
	}
	warnings := r.Warnings
	r = exec(ctx, s, mounts)
	r.ID = s.ID
	r.Warnings = append(warnings, r.Warnings...)
	if r.Execution == "succeeded" && ctx.Err() != nil {
		r.Execution = interrupted(ctx)
		r.Check = ""
		r.Score = nil
		r.Threshold = nil
	}
	if r.Execution == "succeeded" && !p.DryRun {
		for _, c := range s.Connections {
			receipt := d.Proxy.Send(ctx, Delivery{p.WorkspaceID, p.FamilyID, p.AttemptID, s.ID, s.VersionID, c})
			r.Receipts = append(r.Receipts, receipt)
			if receipt.Status != "succeeded" {
				r.Execution = receipt.Status
				r.Reason = "delivery_" + receipt.Status
				break
			}
		}
	}
	return r
}

func interrupted(ctx context.Context) string {
	if ctx.Err() == context.DeadlineExceeded {
		return "timed_out"
	}
	return "canceled"
}
