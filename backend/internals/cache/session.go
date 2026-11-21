package cache

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

func AccessKey(id uint64) string           { return "user:" + strconv.FormatUint(id, 10) + ":access" }
func RefreshKey(id uint64) string          { return "user:" + strconv.FormatUint(id, 10) + ":refresh" }
func RefreshLookupKey(token string) string { return "user:refresh:" + token }
func sessionIDKey(id uint64) string        { return "user:" + strconv.FormatUint(id, 10) + ":session_id" }

const (
	accessTTL  = 15 * time.Minute
	refreshTTL = 7 * 24 * time.Hour
	// 最后一次刷新可能发生在 refresh 到期前，ID 要覆盖新 access 的剩余寿命。
	sessionIDTTL = refreshTTL + accessTTL
)

type Sessions struct{ client *redis.Client }

func NewSessions(client *redis.Client) *Sessions { return &Sessions{client: client} }

// ErrAccessNotFound 区分会话失效与 Redis 查询故障。
var ErrAccessNotFound = errors.New("access session not found")

// GetAccess 只读取当前 access token，不修改会话或延长 TTL。
func (s *Sessions) GetAccess(ctx context.Context, userID uint64) (string, error) {
	client, err := s.clientForDeadline(ctx)
	if err != nil {
		return "", err
	}
	access, err := client.Get(ctx, AccessKey(userID)).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrAccessNotFound
	}
	return access, err
}

func (s *Sessions) clientForDeadline(ctx context.Context) (*redis.Client, error) {
	client := s.client
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, context.DeadlineExceeded
		}
		// 保留原客户端已有的更短超时，不因传入较长期限而延长查询等待。
		for _, configured := range []time.Duration{client.Options().ReadTimeout, client.Options().WriteTimeout} {
			if configured > 0 && configured < remaining {
				remaining = configured
			}
		}
		// go-redis 默认不把 context 的期限用于网络读写。副本共享连接池，
		// 显式限制本次读写等待；不修改原客户端配置，也不关闭共享连接池。
		client = client.WithTimeout(remaining)
	}
	return client, nil
}

// Replace 仅在事务确认提交后返回实际被替换的会话 ID。
func (s *Sessions) Replace(ctx context.Context, userID uint64, access, refresh string) (string, error) {
	refreshKey := RefreshKey(userID)
	sessionKey := sessionIDKey(userID)
	sessionID := rand.Text()
	// WATCH 同时保护旧 refresh 和旧会话 ID，冲突后重新读取两者。
	for attempt := 0; attempt < 32; attempt++ {
		var oldSID string
		err := s.client.Watch(ctx, func(tx *redis.Tx) error {
			oldRefresh, err := tx.Get(ctx, refreshKey).Result()
			if err != nil && !errors.Is(err, redis.Nil) {
				return err
			}
			oldSID, err = tx.Get(ctx, sessionKey).Result()
			if err != nil && !errors.Is(err, redis.Nil) {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				if oldRefresh != "" {
					pipe.Del(ctx, RefreshLookupKey(oldRefresh))
				}
				pipe.Set(ctx, AccessKey(userID), access, accessTTL)
				pipe.Set(ctx, refreshKey, refresh, refreshTTL)
				pipe.Set(ctx, RefreshLookupKey(refresh), strconv.FormatUint(userID, 10), refreshTTL)
				pipe.Set(ctx, sessionKey, sessionID, sessionIDTTL)
				return nil
			})
			return err
		}, refreshKey, sessionKey)
		if err == nil {
			return oldSID, nil
		}
		if !errors.Is(err, redis.TxFailedErr) {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	return "", errors.New("redis session update conflict")
}
