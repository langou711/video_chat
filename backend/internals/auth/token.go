package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const AccessTTL = 15 * time.Minute
const RefreshTTL = 7 * 24 * time.Hour

type Issuer struct{ key []byte }

// NewIssuer 必须由调用方提供签名密钥，不使用默认密钥。
func NewIssuer(key []byte) (*Issuer, error) {
	if len(key) == 0 {
		return nil, errors.New("JWT signing key is required")
	}
	return &Issuer{key: append([]byte(nil), key...)}, nil
}

// ParseAccess 复用签发密钥验签并强制校验 exp；身份只从已验证的字符串 sub 读取。
func (i *Issuer) ParseAccess(access string) (uint64, error) {
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(access, claims, func(token *jwt.Token) (interface{}, error) {
		return i.key, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return 0, err
	}
	// 不读取数字 user_id，避免 JSON 浮点数解析造成大整数精度丢失。
	userID, err := strconv.ParseUint(claims.Subject, 10, 64)
	if err != nil || userID == 0 {
		return 0, errors.New("invalid access token subject")
	}
	return userID, nil
}

func randomToken(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (i *Issuer) Issue(userID uint64) (string, string, error) {
	jti, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	refresh, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	now := time.Now().UTC().Truncate(time.Second)
	claims := jwt.MapClaims{"user_id": userID, "sub": strconv.FormatUint(userID, 10), "iat": now.Unix(), "exp": now.Add(AccessTTL).Unix(), "jti": jti}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(i.key)
	if err != nil {
		return "", "", err
	}
	return access, refresh, nil
}
