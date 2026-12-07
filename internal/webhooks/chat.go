package webhooks

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	formatHusky = "husky"
	formatSlack = "slack"
	formatTeams = "teams"
)

type eventPayload struct {
	Type              string    `json:"type"`
	Intent            string    `json:"intent"`
	OccurredAt        time.Time `json:"occurredAt"`
	TargetEnvironment string    `json:"targetEnvironment"`
	RunID             string    `json:"runId"`
	CandidateSHA      string    `json:"candidateSha"`
	Status            string    `json:"status"`
}

// chatMessage 將已保存的事件轉成聊天平台可顯示的內容。
func chatMessage(format, boardName string, payload []byte) ([]byte, error) {
	var event eventPayload
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, err
	}
	action := "部署"
	if event.Intent == "rollback" {
		action = "退版"
	}
	title := map[string]string{
		"merge_failed":     "❌ 合併失敗",
		"deploy_failed":    "❌ " + action + "失敗",
		"deploy_succeeded": "✅ " + action + "成功",
	}[event.Type]
	title += "：" + boardName + " → " + event.TargetEnvironment
	var lines []string
	if event.CandidateSHA != "" {
		lines = append(lines, "版本："+event.CandidateSHA[:min(12, len(event.CandidateSHA))])
	}
	if event.Status == "ci_failed" {
		lines = append(lines, "原因：CI 執行失敗")
	}
	lines = append(lines,
		"時間："+event.OccurredAt.UTC().Format("2006-01-02 15:04:05 UTC"),
		"執行編號："+event.RunID)

	if format == formatSlack {
		// Slack 以 <…> 表示提及與連結，名稱中的符號須跳脫。
		escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
		return json.Marshal(map[string]string{"text": escape.Replace(title + "\n" + strings.Join(lines, "\n"))})
	}
	// Teams Workflows webhook 接收 Adaptive Card。TextBlock 會解讀 Markdown。
	escape := strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "*", `\*`, "_", `\_`)
	block := func(text, weight string) map[string]any {
		return map[string]any{"type": "TextBlock", "text": escape.Replace(text), "weight": weight, "wrap": true}
	}
	body := []map[string]any{block(title, "Bolder")}
	for _, line := range lines {
		body = append(body, block(line, "Default"))
	}
	return json.Marshal(map[string]any{
		"type": "message",
		"attachments": []map[string]any{{
			"contentType": "application/vnd.microsoft.card.adaptive",
			"content": map[string]any{
				"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
				"type":    "AdaptiveCard", "version": "1.4", "body": body,
			},
		}},
	})
}
