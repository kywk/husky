package pluginrunner

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

func digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

func stage(dir string, files []File) error {
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	for _, f := range files {
		if !safe(f.Path) || f.Digest != "" && digest(f.Data) != f.Digest {
			return invalid
		}
		path := filepath.Join(dir, f.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0444)
		if err != nil {
			return err
		}
		_, err = file.Write(f.Data)
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			return invalid
		}
	}
	return nil
}

// Only read after Docker confirms removal. The tree has no remaining writers.
func read(root *os.Root, path string, limit int64) (File, error) {
	if !safe(path) {
		return File{}, invalid
	}
	parent := "."
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parent = filepath.Join(parent, part)
		info, err := root.Lstat(parent)
		if err != nil {
			return File{}, err
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return File{}, invalid
			}
			continue
		}
		if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Size() > limit {
			return File{}, invalid
		}
	}
	f, err := root.Open(path)
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return File{}, invalid
	}
	return File{Path: path, Digest: digest(data), Data: data}, nil
}

func collect(dir string, s Step, code int) StepResult {
	r := StepResult{Execution: "failed", ExitCode: &code, Reason: "exit_code"}
	if len(s.SuccessExitCodes) == 0 && code != 0 || len(s.SuccessExitCodes) > 0 && !slices.Contains(s.SuccessExitCodes, code) {
		return r
	}
	r.Reason = "invalid_output"
	root, err := os.OpenRoot(dir)
	if err != nil {
		return r
	}
	defer root.Close()
	files := map[string]File{}
	budget := int64(64 << 20)
	for _, o := range s.Outputs {
		f, err := read(root, o.Path, budget)
		if errors.Is(err, os.ErrNotExist) && !o.Required {
			continue
		}
		if err != nil {
			return r
		}
		budget -= int64(len(f.Data))
		files[o.Name] = f
	}
	if s.ResultFile != "" {
		r.Reason = "invalid_result"
		f, err := read(root, s.ResultFile, 1<<20)
		if err != nil {
			return r
		}
		fields, ok := resultFields(f.Data)
		if !ok {
			return r
		}
		if raw, exists := fields["reports"]; exists {
			var reports []string
			if json.Unmarshal(raw, &reports) != nil || reports == nil {
				return r
			}
			for _, report := range reports {
				if _, ok := files[report]; !ok {
					return r
				}
			}
		}
		if raw, exists := fields["summary"]; exists {
			var summary *string
			if json.Unmarshal(raw, &summary) != nil || summary == nil {
				return r
			}
		}
		if c := s.Check; c != nil {
			var score *float64
			if json.Unmarshal(fields[c.Metric], &score) != nil || score == nil {
				return r
			}
			threshold, _ := number(s.Parameters[c.Parameter])
			r.Score = score
			r.Threshold = &threshold
			r.Check = "passed"
			if *score < threshold {
				r.Check = "advisory"
			}
		}
	}
	r.Outputs = files
	r.Execution = "succeeded"
	r.Reason = ""
	return r
}

func resultFields(data []byte) (map[string]json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, false
	}
	fields := map[string]json.RawMessage{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, false
		}
		name, ok := key.(string)
		if !ok || fields[name] != nil {
			return nil, false
		}
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return nil, false
		}
		fields[name] = raw
	}
	if _, err = dec.Token(); err != nil {
		return nil, false
	}
	_, err = dec.Token()
	return fields, err == io.EOF
}
