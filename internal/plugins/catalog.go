package plugins

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"

	"husky/internal/secrets"
	"husky/internal/store"
)

func (a api) catalog() {
	for path, kind := range map[string]string{"templates": "version", "drafts": "draft", "images": "image", "credentials": "connection", "runners": "runner"} {
		permission := "manage"
		switch kind {
		case "version":
			permission = "read"
		case "image", "draft":
			permission = "develop"
		}
		a.route("GET "+ws+path, permission, list(kind))
	}
	a.route("GET "+ws+"drafts/{id}", "develop", read("draft"))
	a.route("GET "+ws+"versions/{id}", "read", read("version"))
	a.route("GET "+ws+"images/{id}", "develop", read("image"))
	a.route("POST "+ws+"templates", "develop", draft)
	a.route("PUT "+ws+"drafts/{id}", "develop", draft)
	a.route("POST "+ws+"drafts/{id}/validate", "develop", publish(false))
	a.route("POST "+ws+"drafts/{id}/publish", "manage", publish(true))
	a.route("POST "+ws+"versions/{id}/disable", "manage", setStatus("version", "disabled"))
	a.route("GET "+ws+"versions/{id}/references", "read", references)
	a.route("POST "+ws+"images", "develop", image)
	a.route("POST "+ws+"images/{id}/approve", "manage", setStatus("image", "approved"))
	a.route("PUT "+ws+"images/{id}/lock", "manage", change("image", "locked"))
	a.route("POST "+ws+"credentials", "manage", connection)
	a.route("PUT "+ws+"credentials/{id}", "manage", connection)
	a.route("POST "+ws+"credentials/{id}/revoke", "manage", setStatus("connection", "revoked"))
	a.route("PUT "+ws+"runner-bindings", "manage", binding)
}
func setStatus(kind, status string) action {
	return func(s *scope, r *http.Request, in object) (any, error) {
		d, err := s.get("", kind, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if d["status"] == "deleted" {
			return nil, store.ErrNotFound
		}
		d["status"] = status
		out, err := s.save("", kind, text(d["id"]), number(in["expectedRevision"]), d)
		delete(out, "secretRef")
		return out, err
	}
}
func draft(s *scope, r *http.Request, in object) (any, error) {
	id := r.PathValue("id")
	rev := 0
	d := object{"name": in["name"], "templateId": in["templateId"]}
	if id == "" {
		id = uid()
		if text(d["templateId"]) == "" {
			d["templateId"] = uid()
		}
	} else {
		var err error
		d, err = s.get("", "draft", id)
		if err != nil {
			return nil, err
		}
		rev = number(in["expectedRevision"])
	}
	if text(d["name"]) == "" || text(in["yaml"]) == "" {
		return nil, invalid("missing_fields")
	}
	d["draftId"] = id
	d["yaml"] = in["yaml"]
	return s.save("", "draft", id, rev, d)
}
func publish(commit bool) action {
	return func(s *scope, r *http.Request, in object) (any, error) {
		d, err := s.get("", "draft", r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if number(in["expectedRevision"]) != number(d["revision"]) {
			return nil, conflict("revision_conflict")
		}
		raw := text(in["yaml"])
		if raw == "" {
			raw = text(d["yaml"])
		}
		parsed, err := schema(raw)
		if err != nil {
			return nil, err
		}
		meta, rt := obj(parsed["metadata"]), obj(parsed["runtime"])
		img, err := s.get("", "image", text(rt["imageId"]))
		if err != nil || img["status"] != "approved" {
			return nil, invalid("unapproved_image")
		}
		if !commit {
			return object{"schema": parsed}, nil
		}
		if raw != text(d["yaml"]) {
			return nil, conflict("save_draft_first")
		}
		var mismatch bool
		err = s.tx.QueryRow(s.ctx, `SELECT EXISTS(SELECT 1 FROM plugin_current WHERE workspace_id=$1 AND kind='version' AND ((data->>'name'=$2)<>(data->>'templateId'=$3)))`, s.workspace, meta["name"], d["templateId"]).Scan(&mismatch)
		if err != nil {
			return nil, err
		}
		if mismatch {
			return nil, conflict("template_name_conflict")
		}
		id := uid()
		return s.save("", "version", id, 0, object{"versionId": id, "templateId": d["templateId"], "name": meta["name"], "displayName": meta["displayName"], "category": meta["category"], "version": meta["version"], "status": "published", "imageId": rt["imageId"], "digest": img["digest"], "schema": parsed, "yaml": raw})
	}
}
func references(s *scope, r *http.Request, _ object) (any, error) {
	return s.items(`SELECT jsonb_build_object('boardId',board_scope,'lineId',data->>'lineId','stageId',data->>'stageId') FROM plugin_current d
 WHERE workspace_id=$1 AND kind='flow' AND data @> jsonb_build_object('groups',jsonb_build_array(jsonb_build_object('steps',jsonb_build_array(jsonb_build_object('versionId',$2::text)))))
 AND ($3 OR EXISTS(SELECT 1 FROM plugin_grants g WHERE g.workspace_id=d.workspace_id AND g.subject=$4 AND (g.board_scope='' OR g.board_scope=d.board_scope)))`, s.workspace, r.PathValue("id"), s.manage, s.actor)
}
func binding(s *scope, _ *http.Request, in object) (any, error) {
	id := text(in["poolId"])
	if !identifier.MatchString(id) || !allowed("POOLS", id) || number(in["capacity"]) < 1 || number(in["concurrency"]) < 1 || number(in["concurrency"]) > number(in["capacity"]) {
		return nil, invalid("invalid_pool")
	}
	return s.save("", "runner", id, number(in["expectedRevision"]), object{"poolId": id, "name": id, "capacity": in["capacity"], "concurrency": in["concurrency"], "status": "bound"})
}
func allowed(key, value string) bool {
	return value != "" && slices.Contains(strings.Split(os.Getenv("HUSKY_PLUGINS_"+key), ","), value)
}
func connection(s *scope, r *http.Request, in object) (any, error) {
	id := r.PathValue("id")
	ref := text(in["secretRef"])
	if id == "" {
		id = uid()
	} else {
		prev, err := s.get("", "connection", id)
		if err != nil {
			return nil, err
		}
		if ref == "" {
			ref = text(prev["secretRef"])
		}
	}
	if !identifier.MatchString(text(in["alias"])) || !secrets.ValidRef(ref) || !allowed("OUTBOUND_REFS", ref) || secrets.CheckRef(ref) != nil {
		return nil, invalid("invalid_reference")
	}
	for _, v := range array(in["versionIds"]) {
		if _, err := s.get("", "version", text(v)); err != nil {
			return nil, invalid("invalid_version")
		}
	}
	for _, v := range array(in["destinations"]) {
		if !allowed("DESTINATIONS", text(v)) || !strings.HasPrefix(text(v), "https://") {
			return nil, invalid("invalid_destination")
		}
	}
	if len(array(in["destinations"])) != 1 || len(array(in["actions"])) == 0 {
		return nil, invalid("invalid_connection")
	}
	var exists bool
	if err := s.tx.QueryRow(s.ctx, `SELECT EXISTS(SELECT 1 FROM plugin_current WHERE workspace_id=$1 AND kind='connection' AND data->>'alias'=$2 AND id<>$3 AND data->>'status'='active')`, s.workspace, in["alias"], id).Scan(&exists); err != nil {
		return nil, err
	}
	if exists {
		return nil, conflict("duplicate_alias")
	}
	d, err := s.save("", "connection", id, number(in["expectedRevision"]), object{"secretRef": ref, "alias": in["alias"], "actions": in["actions"], "destinations": in["destinations"], "versionIds": in["versionIds"], "status": "active"})
	delete(d, "secretRef")
	return d, err
}

var pinned = regexp.MustCompile("^([a-z0-9.-]+(:[0-9]+)?)/[a-z0-9_./-]+@(sha256:[a-f0-9]{64})$")

func readUpload(w http.ResponseWriter, r *http.Request) (object, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 129<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, invalid("invalid_upload")
	}
	d := object{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, invalid("invalid_upload")
		}
		b, err := io.ReadAll(part)
		if err != nil || len(b) > 128<<20 {
			return nil, problem{413, "size_limit"}
		}
		if part.FormName() == "file" {
			d["archive"] = b
			d["filename"] = part.FileName()
		}
	}
	if d["archive"] == nil {
		return nil, invalid("missing_file")
	}
	return d, nil
}
func archiveDigest(b []byte) (string, error) {
	t := tar.NewReader(bytes.NewReader(b))
	seen := map[string]string{}
	var manifest []struct {
		Config string
		Layers []string
	}
	for {
		h, e := t.Next()
		if e == io.EOF {
			break
		}
		if e != nil || !safePath(strings.TrimSuffix(h.Name, "/")) || len(seen) > 10000 {
			return "", invalid("invalid_archive")
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg || seen[h.Name] != "" {
			return "", invalid("invalid_archive")
		}
		if h.Name == "manifest.json" {
			if h.Size > 1<<20 || json.NewDecoder(t).Decode(&manifest) != nil {
				return "", invalid("invalid_manifest")
			}
			seen[h.Name] = "manifest"
			continue
		}
		hash := sha256.New()
		if _, e = io.Copy(hash, t); e != nil {
			return "", invalid("invalid_archive")
		}
		seen[h.Name] = "sha256:" + hex.EncodeToString(hash.Sum(nil))
	}
	if len(manifest) != 1 || !strings.HasPrefix(seen[manifest[0].Config], "sha256:") {
		return "", invalid("invalid_manifest")
	}
	for _, l := range manifest[0].Layers {
		if seen[l] == "" {
			return "", invalid("missing_layer")
		}
	}
	return seen[manifest[0].Config], nil
}
func image(s *scope, _ *http.Request, in object) (any, error) {
	id := uid()
	ref := text(in["reference"])
	d := object{"reference": ref, "name": ref, "status": "pending", "locked": false, "sizeBytes": 0}
	if b, ok := in["archive"].([]byte); ok {
		digest, err := archiveDigest(b)
		if err != nil {
			return nil, err
		}
		d["name"] = in["filename"]
		d["digest"] = digest
		if err = s.reserve(int64(len(b))); err != nil {
			return nil, err
		}
		d["sizeBytes"] = len(b)
		if _, err = s.tx.Exec(s.ctx, `INSERT INTO plugin_image_data VALUES($1,$2,$3)`, s.workspace, id, b); err != nil {
			return nil, err
		}
	} else {
		m := pinned.FindStringSubmatch(ref)
		if m == nil || !allowed("REGISTRIES", m[1]) || strings.Contains(ref, "..") {
			return nil, invalid("approved_registry_digest_required")
		}
		if text(in["pullCredentialId"]) != "" {
			return nil, invalid("runner_registry_auth_required")
		}
		d["digest"] = m[3]
	}
	return s.save("", "image", id, 0, d)
}
