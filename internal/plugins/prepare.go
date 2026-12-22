package plugins

import (
	"context"
	"crypto/sha256"
	"fmt"
	"husky/internal/pluginrunner"
	"husky/internal/pluginsource"
	"husky/internal/plugintransport"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func checksum(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }
func files(dir string) ([]pluginrunner.File, error) {
	var result []pluginrunner.File
	e := fs.WalkDir(os.DirFS(dir), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() || !safePath(path) {
			return invalid("unsafe_input")
		}
		b, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			return err
		}
		result = append(result, pluginrunner.File{Path: path, Data: b, Digest: checksum(b)})
		return nil
	})
	return result, e
}
func (b Backend) prepare(ctx context.Context, j *plugintransport.Job, event pluginsource.Event) error {
	p := &j.Plan
	pool := b.DB.Pool()
	var opts object
	var kind string
	err := pool.QueryRow(ctx, `SELECT j.inputs,d.data->>'kind' FROM plugin_jobs j JOIN plugin_current d ON d.workspace_id=j.workspace_id AND j.board_scope=d.board_scope AND d.kind='run' AND d.id=j.id WHERE j.id=$1 AND j.workspace_id=$2`, j.AttemptID, p.WorkspaceID).Scan(&opts, &kind)
	if err != nil {
		return err
	}
	if !enabled("CATALOG") || kind == "automatic" && !enabled("AUTOMATIC") || kind != "automatic" && !enabled("MANUAL") {
		return conflict("dispatch_paused")
	}
	seen := map[string]bool{}
	size := 0
	wantSource, wantArtifacts := false, false
	for gi, group := range p.Groups {
		for i, step := range group {
			if !step.Enabled {
				continue
			}
			if !strings.HasPrefix(step.VersionID, "draft:") || !p.DryRun {
				var active bool
				err = pool.QueryRow(ctx, `SELECT data->>'status'='published' AND data->>'digest'=$3 FROM plugin_current WHERE workspace_id=$1 AND kind='version' AND id=$2`, p.WorkspaceID, step.VersionID, step.Image).Scan(&active)
				if err != nil || !active {
					return conflict("version_disabled")
				}
			}
			var img plugintransport.Image
			err = pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(i.data->>'reference',''),i.data->>'digest'),a.content FROM plugin_current i LEFT JOIN plugin_image_data a ON a.id=i.id AND a.workspace_id=i.workspace_id WHERE i.workspace_id=$1 AND i.kind='image' AND i.data->>'digest'=$2 AND i.data->>'status'='approved' ORDER BY i.recorded_at LIMIT 1`, p.WorkspaceID, step.Image).Scan(&img.Reference, &img.Save)
			if err != nil {
				return err
			}
			p.Groups[gi][i].Image = img.Reference
			if !seen[img.Reference] {
				img.Approved = true
				if img.Save != nil {
					img.SaveDigest = checksum(img.Save)
					size += len(img.Save)
				}
				if size > 180<<20 {
					return invalid("images_too_large")
				}
				j.Images = append(j.Images, img)
				seen[img.Reference] = true
			}
			wantSource = wantSource || step.Source != "none"
			wantArtifacts = wantArtifacts || step.Artifacts != "none"
		}
	}
	if p.DryRun {
		p.Source = []pluginrunner.File{{Path: "README.md", Data: []byte("Husky synthetic fixture")}}
		p.Artifacts = []pluginrunner.File{{Path: "fixture.txt", Data: []byte("synthetic")}}
		return nil
	}
	base := os.Getenv("HUSKY_PLUGINS_SCRATCH")
	if !filepath.IsAbs(base) {
		return invalid("invalid_scratch")
	}
	dir, err := os.MkdirTemp(base, "inputs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	reader := pluginsource.Reader{DB: b.DB, ArtifactDir: os.Getenv("HUSKY_ARTIFACT_DIRECTORY")}
	if wantSource && obj(opts["source"])["mode"] != "none" {
		if reader.Prepare(ctx, event, pluginsource.Inputs{SourceMode: "sha"}, dir) == nil {
			p.Source, err = files(filepath.Join(dir, "source"))
			if err != nil {
				return err
			}
		}
	}
	a := obj(opts["artifacts"])
	if wantArtifacts && len(array(a["paths"])) > 0 {
		if reader.Prepare(ctx, event, pluginsource.Inputs{Job: text(a["job"]), Paths: stringList(a["paths"])}, dir) == nil {
			p.Artifacts, err = files(filepath.Join(dir, "artifacts"))
			if err != nil {
				return err
			}
		}
	}
	for _, f := range append(p.Source, p.Artifacts...) {
		size += len(f.Data)
	}
	if size > 180<<20 {
		return invalid("inputs_too_large")
	}
	return nil
}
