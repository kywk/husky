package domain

import "time"

// ExternalIdentity 由已驗證的 LDAP 目錄資料 建立。Issuer 與 Subject 使用原值。
type ExternalIdentity struct {
	Issuer      string
	Subject     string
	DisplayName string
	Email       string
}

type NamedUser struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email,omitempty"`
}

// Session 是成功登入或查詢有效工作階段後可回傳給瀏覽器的資料。
type Session struct {
	User      NamedUser `json:"user"`
	ExpiresAt time.Time `json:"expiresAt"`
	CSRFToken string    `json:"csrfToken"`
}

func (s Session) Subject() Subject {
	return Subject{ID: s.User.ID, NamedUser: s.User.ID != ""}
}
