package cache

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrInvalidRefresh 表示刷新会话缺失、已过期或双向关系不一致。
var ErrInvalidRefresh = errors.New("invalid refresh session")

// Rotate 在 WATCH 保护下验证旧凭据、调用签发函数并替换会话。
// issue 由 Service 提供；签发失败时不提交，只在 EXEC 成功后返回新令牌。
func (s *Sessions) Rotate(ctx context.Context, userID uint64, oldRefresh string, issue func() (string, string, error)) (string, string, error) {
	refreshKey := RefreshKey(userID)
	oldLookupKey := RefreshLookupKey(oldRefresh)
	sessionKey := sessionIDKey(userID)
	id := strconv.FormatUint(userID, 10)
	var refreshDeadline, lookupDeadline time.Duration
	for attempt := 0; attempt < 32; attempt++ {
		var access, refresh string
		err := s.client.Watch(ctx, func(tx *redis.Tx) error {
			// 每次重试都验证原请求的旧令牌，不能采用并发登录或刷新的新凭据。
			for key, want := range map[string]string{refreshKey: oldRefresh, oldLookupKey: id} {
				value, err := tx.Get(ctx, key).Result()
				if errors.Is(err, redis.Nil) {
					return ErrInvalidRefresh
				}
				if err != nil {
					return err
				}
				if value != want {
					return ErrInvalidRefresh
				}
			}
			// PEXPIRETIME 读取 Redis 的绝对毫秒到期时间；缺失或永久键均不接受。
			for key, deadline := range map[string]*time.Duration{refreshKey: &refreshDeadline, oldLookupKey: &lookupDeadline} {
				expiresAt, err := tx.PExpireTime(ctx, key).Result()
				if err != nil {
					return err
				}
				if expiresAt <= 0 {
					return ErrInvalidRefresh
				}
				// 即使冲突重试时有人延长了旧键，也不超过本请求首次读到的期限。
				if *deadline == 0 || expiresAt < *deadline {
					*deadline = expiresAt
				}
			}
			now, err := tx.Time(ctx).Result()
			if err != nil {
				return err
			}
			if refreshDeadline.Milliseconds() <= now.UnixMilli() || lookupDeadline.Milliseconds() <= now.UnixMilli() {
				return ErrInvalidRefresh
			}
			sessionID, err := tx.Get(ctx, sessionKey).Result()
			if err != nil && !errors.Is(err, redis.Nil) {
				return err
			}
			access, refresh, err = issue()
			if err != nil {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				pipe.Set(ctx, AccessKey(userID), access, accessTTL)
				// 已分配的 ID 原样保留。旧会话未建过连接时，可在第一次刷新中分配。
				if sessionID == "" {
					pipe.Set(ctx, sessionKey, rand.Text(), sessionIDTTL)
				}
				// 显式 PXAT 保留毫秒精度，不将已读到的剩余时长重新作为相对 TTL。
				pipe.Do(ctx, "SET", refreshKey, refresh, "PXAT", refreshDeadline.Milliseconds())
				pipe.Del(ctx, oldLookupKey)
				pipe.Do(ctx, "SET", RefreshLookupKey(refresh), id, "PXAT", lookupDeadline.Milliseconds())
				return nil
			})
			return err
		}, refreshKey, oldLookupKey, sessionKey)
		if err == nil {
			return access, refresh, nil
		}
		if !errors.Is(err, redis.TxFailedErr) {
			return "", "", err
		}
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
	}
	return "", "", errors.New("redis refresh update conflict")
}
