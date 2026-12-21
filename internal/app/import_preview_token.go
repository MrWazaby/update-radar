package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

const importPreviewTokenTTL = 10 * time.Minute

type importPreviewClaims struct {
	ExpiresAt int64  `json:"expires_at"`
	UserID    string `json:"user_id"`
	Hash      string `json:"hash"`
}

func (s *Server) importPreviewKey() []byte {
	key := sha256.Sum256(append([]byte("update-radar/import-preview\x00"), []byte(s.Config.EncryptionKey)...))
	return key[:]
}

func (s *Server) issueImportPreviewToken(userID, hash string, now time.Time) string {
	claims, _ := json.Marshal(importPreviewClaims{ExpiresAt: now.Add(importPreviewTokenTTL).Unix(), UserID: userID, Hash: hash})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, s.importPreviewKey())
	_, _ = mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) validImportPreviewToken(token, userID, hash string, now time.Time) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false
	}
	mac := hmac.New(sha256.New, s.importPreviewKey())
	_, _ = mac.Write([]byte(parts[0]))
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(signature, mac.Sum(nil)) {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var claims importPreviewClaims
	if json.Unmarshal(payload, &claims) != nil || now.Unix() >= claims.ExpiresAt {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(claims.UserID), []byte(userID)) == 1 && subtle.ConstantTimeCompare([]byte(claims.Hash), []byte(hash)) == 1
}
