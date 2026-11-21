package user

import "sync"

// userLocks 属于共享 Service，只保证本 Go 实例内同一用户的登录与改密串行。
type userLocks struct {
	mu    sync.Mutex
	users map[uint64]*userLock
}

type userLock struct {
	mu   sync.Mutex
	refs int
}

func (l *userLocks) lock(id uint64) func() {
	l.mu.Lock()
	if l.users == nil {
		l.users = make(map[uint64]*userLock)
	}
	entry := l.users[id]
	if entry == nil {
		entry = &userLock{}
		l.users[id] = entry
	}
	// 等待者也计数，避免持锁请求结束后删除了等待者即将使用的锁。
	entry.refs++
	l.mu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(l.users, id)
		}
		l.mu.Unlock()
	}
}
