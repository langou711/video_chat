package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/redis/go-redis/v9"
)

// ValidateAccessSession 从同一快照校验 access 并获取会话 ID，供 WebSocket 登记使用。
func (s *Sessions) ValidateAccessSession(ctx context.Context, userID uint64, access string) (string, error) {
	client, err := s.clientForDeadline(ctx)
	if err != nil {
		return "", err
	}
	keys := []string{AccessKey(userID), sessionIDKey(userID)}
	sessionID, err := checkAccessSession(client.MGet(ctx, keys...), access)
	if err != nil || sessionID != "" {
		return sessionID, err
	}

	// 旧会话首次登记时才补写 ID。在 WATCH 下重新检查 access，避免给已替换的会话补写。
	for attempt := 0; attempt < 32; attempt++ {
		err := client.Watch(ctx, func(tx *redis.Tx) error {
			var err error
			sessionID, err = checkAccessSession(tx.MGet(ctx, keys...), access)
			if err != nil || sessionID != "" {
				return err
			}
			sessionID = legacySessionID(access)
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				pipe.Set(ctx, keys[1], sessionID, sessionIDTTL)
				return nil
			})
			return err
		}, keys...)
		if err == nil {
			return sessionID, nil
		}
		if !errors.Is(err, redis.TxFailedErr) {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	return "", errors.New("redis session ID update conflict")
}

func checkAccessSession(query *redis.SliceCmd, access string) (string, error) {
	values, err := query.Result()
	if err != nil {
		return "", err
	}
	if current, _ := values[0].(string); current == "" || current != access {
		return "", ErrInvalidAccess
	}
	sessionID, _ := values[1].(string)
	return sessionID, nil
}

func legacySessionID(access string) string {
	sum := sha256.Sum256([]byte(access))
	return hex.EncodeToString(sum[:])
}
