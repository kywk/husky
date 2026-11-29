package domain

// Subject 由身分介面建立。只有明確啟用的開發管理員身分可設定 DevelopmentAdmin。
type Subject struct {
	ID               string
	DevelopmentAdmin bool
}
