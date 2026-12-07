package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// maxReturnPath 讓加密後的登入嘗試 cookie 維持在瀏覽器的 4 KiB 上限內。
const maxReturnPath = 2048

type loginAttempt struct {
	state, nonce, verifier string
	returnTo               string
	expiresAt              time.Time
}

// attemptSealer 將登入嘗試加密並驗章後交給瀏覽器保存，伺服器不留待完成清單。
type attemptSealer struct{ aead cipher.AEAD }

func newAttemptSealer(clientSecret string) (attemptSealer, error) {
	key, err := hkdf.Key(sha256.New, []byte(clientSecret), nil, "husky/oidc/login-attempt/v1", 32)
	if err != nil {
		return attemptSealer{}, fmt.Errorf("derive login attempt key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return attemptSealer{}, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return attemptSealer{aead: aead}, err
}

func (s attemptSealer) seal(attempt loginAttempt) string {
	// 各欄位皆不含換行：隨機值為 base64url，返回路徑已拒絕控制字元。
	plain := strings.Join([]string{
		attempt.state, attempt.nonce, attempt.verifier,
		strconv.FormatInt(attempt.expiresAt.Unix(), 10), attempt.returnTo,
	}, "\n")
	return base64.RawURLEncoding.EncodeToString(s.aead.Seal(nil, nil, []byte(plain), nil))
}

// open 拒絕遭竄改、以其他金鑰簽發或已到期的登入嘗試。
func (s attemptSealer) open(value string, now time.Time) (loginAttempt, bool) {
	sealed, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil {
		return loginAttempt{}, false
	}
	plain, err := s.aead.Open(nil, nil, sealed, nil)
	if err != nil {
		return loginAttempt{}, false
	}
	fields := strings.Split(string(plain), "\n")
	if len(fields) != 5 {
		return loginAttempt{}, false
	}
	expires, err := strconv.ParseInt(fields[3], 10, 64)
	if err != nil || !time.Unix(expires, 0).After(now) {
		return loginAttempt{}, false
	}
	return loginAttempt{
		state: fields[0], nonce: fields[1], verifier: fields[2],
		returnTo: fields[4], expiresAt: time.Unix(expires, 0),
	}, true
}
