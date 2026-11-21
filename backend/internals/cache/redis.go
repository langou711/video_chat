package cache

import "github.com/redis/go-redis/v9"

// NewClient 创建可复用的 Redis 客户端；调用方负责配置和关闭。
func NewClient(options *redis.Options) *redis.Client { return redis.NewClient(options) }
