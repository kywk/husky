// Package message 保存所有送到介面的固定中文句與代碼，兩者只在 catalog.go 定義。
// 回應沿用中文句，另附代碼與參數，讓其他語言的介面以代碼翻譯。
package message

import (
	"maps"
	"slices"
	"strings"
)

// Message 可嵌入 API 回應，也以相同格式存成 jsonb。零值表示沒有訊息。
// 由外部系統提供的文字只有 Reason，沒有代碼。
type Message struct {
	Reason       string            `json:"reason,omitempty"`
	ReasonCode   string            `json:"reasonCode,omitempty"`
	ReasonParams map[string]string `json:"reasonParams,omitempty"`
}

// With 填入一個參數，句子中的 {name} 換成 value。
func (m Message) With(name, value string) Message {
	params := maps.Clone(m.ReasonParams)
	if params == nil {
		params = map[string]string{}
	}
	params[name] = value
	m.ReasonParams = params
	m.Reason = strings.ReplaceAll(m.Reason, "{"+name+"}", value)
	return m
}

// Err 把訊息當成錯誤傳遞，以 errors.As 取回 Error。
func (m Message) Err() error { return Error{m} }

type Error struct{ Message }

func (e Error) Error() string { return e.Reason }

var catalog = map[string]string{}

func define(code, text string) Message {
	if catalog[code] != "" {
		panic("duplicate message code " + code)
	}
	catalog[code] = text
	return Message{Reason: text, ReasonCode: code}
}

// Codes 依字母順序列出全部代碼，供語言包檢查。
func Codes() []string { return slices.Sorted(maps.Keys(catalog)) }
