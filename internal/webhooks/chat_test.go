package webhooks

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatMessagesAreReadableAndEscaped(t *testing.T) {
	rollback := []byte(`{"type":"deploy_succeeded","intent":"rollback","occurredAt":"2026-12-08T01:02:03.000000Z",
		"targetEnvironment":"prod","runId":"run-1","candidateSha":"0123456789abcdef"}`)
	slack, err := chatMessage(formatSlack, "支付 <!channel>", rollback)
	if err != nil {
		t.Fatal(err)
	}
	var message struct{ Text string }
	if err := json.Unmarshal(slack, &message); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"退版成功", "支付 &lt;!channel&gt;", "prod", "版本：0123456789ab\n", "2026-12-08 01:02:03 UTC"} {
		if !strings.Contains(message.Text, want) {
			t.Errorf("slack message %q misses %q", message.Text, want)
		}
	}
	teams, err := chatMessage(formatTeams, "[支付](https://evil.example)",
		[]byte(`{"type":"deploy_failed","occurredAt":"2026-12-08T01:02:03Z","status":"ci_failed"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"type":"AdaptiveCard"`, "部署失敗", "CI 執行失敗", `\\[支付\\](`} {
		if !strings.Contains(string(teams), want) {
			t.Errorf("teams message %s misses %q", teams, want)
		}
	}
}

func TestChatEndpointKeepsURLSecret(t *testing.T) {
	policy, _ := fixturePolicy(t)
	var host string
	for entry := range policy.hosts {
		host = strings.TrimSuffix(entry, ":443")
	}
	address := "https://" + host + "/services/secret-token"
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(policy.keyDir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("chat", address+"\n")
	write("elsewhere", "https://elsewhere.example/services/secret-token")

	enabled := true
	input := func(ref string) endpointInput {
		return endpointInput{Name: "聊天", Format: formatSlack, URLRef: &ref, Events: []string{"deploy_failed"}, Enabled: &enabled}
	}
	saved, err := policy.validate(context.Background(), input("ref:chat"), endpointVersion{})
	if err != nil {
		t.Fatal(err)
	}
	if body, _ := json.Marshal(saved.endpoint); strings.Contains(string(body), "secret-token") || strings.Contains(string(body), "url") {
		t.Fatalf("response leaks destination: %s", body)
	}
	for _, ref := range []string{"ref:elsewhere", "ref:missing", "ref:../chat", "env:HOME", ""} {
		if _, err := policy.validate(context.Background(), input(ref), endpointVersion{}); err == nil || strings.Contains(err.Error(), "secret-token") {
			t.Errorf("ref %q: %v", ref, err)
		}
	}
	direct := input("ref:chat")
	direct.URL = address
	if _, err := policy.validate(context.Background(), direct, endpointVersion{}); err == nil {
		t.Error("chat endpoint accepted a plain URL")
	}

	var requests int
	transport := roundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		body, _ := io.ReadAll(r.Body)
		if r.URL.String() != address || r.Header.Get("X-Husky-Signature") != "" || !strings.Contains(string(body), `"text"`) {
			t.Errorf("unexpected chat request: %s %s", r.Header, body)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	job := deliveryJob{id: "d", eventID: "e", format: formatSlack, urlRef: "ref:chat", payload: []byte(`{"type":"deploy_failed"}`)}
	if result := send(context.Background(), policy, transport, job); result.code != "" {
		t.Fatalf("send: %+v", result)
	}
	for ref, code := range map[string]string{"ref:elsewhere": "destination_rejected", "ref:missing": "url_ref_unavailable"} {
		job.urlRef = ref
		if result := send(context.Background(), policy, transport, job); result.code != code {
			t.Errorf("ref %q: %+v", ref, result)
		}
	}
	if requests != 1 {
		t.Fatalf("requests = %d", requests)
	}
}

func TestPostgresChatEndpointDeliversWithoutStoringURL(t *testing.T) {
	f := newDatabaseFixture(t)
	policy, _ := fixturePolicy(t)
	address := "https://" + fixtureHost + "/services/secret-token"
	if err := os.WriteFile(filepath.Join(policy.keyDir, "chat"), []byte(address), 0o600); err != nil {
		t.Fatal(err)
	}
	ledger := registry{f.db.Pool()}
	enabled, ref := true, "ref:chat"
	input := endpointInput{Name: "聊天", Format: formatTeams, URLRef: &ref, Events: []string{"merge_failed"}, Enabled: &enabled}
	v, err := policy.validate(f.ctx, input, endpointVersion{})
	must(t, err)
	created, err := ledger.create(f.ctx, f.target, v)
	must(t, err)
	listed, err := ledger.list(f.ctx, f.target, false)
	must(t, err)
	if len(listed) != 1 || listed[0].Format != formatTeams || listed[0].URL != "" || listed[0].SigningConfigured {
		t.Fatalf("listed: %+v", listed)
	}
	makeConflict(t, f)
	var sent []byte
	w := worker{ledger, policy, roundTrip(func(r *http.Request) (*http.Response, error) {
		sent, _ = io.ReadAll(r.Body)
		return &http.Response{StatusCode: http.StatusAccepted, Body: http.NoBody}, nil
	})}
	if _, err := w.step(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sent), "合併失敗："+f.local.Name) {
		t.Fatalf("sent: %s", sent)
	}
	history := endpointsOf(t, f, created.ID)
	if len(history) != 1 || history[0].State != "delivered" {
		t.Fatalf("history: %+v", history)
	}

	// 改回 husky 格式會清掉網址參照並取消舊路由。
	current, err := getEndpoint(f.ctx, ledger.pool, f.target, created.ID, false)
	must(t, err)
	key := fixtureKeyRef
	next, err := policy.validate(f.ctx, endpointInput{Name: "機器", Format: formatHusky, URL: address, SigningKeyRef: &key,
		Events: input.Events, Enabled: &enabled}, current)
	must(t, err)
	updated, err := ledger.update(f.ctx, f.target, next)
	must(t, err)
	if updated.Format != formatHusky || updated.URL != address || updated.Revision != 2 {
		t.Fatalf("updated: %+v", updated)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
