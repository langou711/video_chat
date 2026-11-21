package cache

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"
)

// ErrInvalidAccess 表示请求令牌已不是用户当前的有效 access 会话。
var ErrInvalidAccess = errors.New("invalid access session")

// Clear 清除当前会话；与刷新冲突时重新读取当前 refresh 后再删除。
// 删除 refresh 键会使旧刷新事务的 WATCH 失效，不能在清理后重建会话。
func (s *Sessions) Clear(ctx context.Context, userID uint64) error {
	_, err := s.clear(ctx, userID, "")
	return err
}

// Logout 仅在条件事务提交成功时返回实际撤销的会话 ID。
func (s *Sessions) Logout(ctx context.Context, userID uint64, access string) (string, error) {
	if userID == 0 || access == "" {
		return "", ErrInvalidAccess
	}
	return s.clear(ctx, userID, access)
}

// expectedAccess 为空仅供 Clear 使用，保留改密的账号级会话撤销语义。
func (s *Sessions) clear(ctx context.Context, userID uint64, expectedAccess string) (string, error) {
	accessKey, refreshKey := AccessKey(userID), RefreshKey(userID)
	sessionKey := sessionIDKey(userID)
	for attempt := 0; attempt < 32; attempt++ {
		var sessionID string
		err := s.client.Watch(ctx, func(tx *redis.Tx) error {
			if expectedAccess != "" {
				// 每次重试仍比较原请求令牌，校验与删除必须处于同一次条件事务中。
				current, err := tx.Get(ctx, accessKey).Result()
				if errors.Is(err, redis.Nil) {
					return ErrInvalidAccess
				}
				if err != nil {
					return err
				}
				if current != expectedAccess {
					return ErrInvalidAccess
				}
				sessionID, err = tx.Get(ctx, sessionKey).Result()
				if err != nil && !errors.Is(err, redis.Nil) {
					return err
				}
				if sessionID == "" {
					sessionID = legacySessionID(expectedAccess)
				}
			}
			refresh, err := tx.Get(ctx, refreshKey).Result()
			if err != nil && !errors.Is(err, redis.Nil) {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				keys := []string{accessKey, refreshKey, sessionKey}
				if refresh != "" {
					keys = append(keys, RefreshLookupKey(refresh))
				}
				pipe.Del(ctx, keys...)
				return nil
			})
			return err
		}, accessKey, refreshKey, sessionKey)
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
	return "", errors.New("redis session cleanup conflict")
}
