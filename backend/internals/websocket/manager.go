package websocket

import (
	"context"
	"sync"

	ws "github.com/gorilla/websocket"
)

// Manager 由路由装配后共享，维护单实例内的已认证连接及匹配状态。
type Manager struct {
	mu          sync.Mutex
	connections map[uint64]registration
	operations  map[uint64]*userOperation
	waiting     *matchTicket
	matches     map[*ws.Conn]*matchPair
}

type registration struct {
	sessionID string
	conn      *ws.Conn
	outgoing  chan<- matchMessage
}

type userOperation struct {
	busy chan struct{}
	refs int
}

func NewManager() *Manager {
	return &Manager{
		connections: make(map[uint64]registration),
		operations:  make(map[uint64]*userOperation),
		matches:     make(map[*ws.Conn]*matchPair),
	}
}

// LockUser 串行化同账号的会话校验与登记、撤销与摘除。map 锁只保护内存。
func (m *Manager) LockUser(ctx context.Context, userID uint64) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	op := m.operations[userID]
	if op == nil {
		op = &userOperation{busy: make(chan struct{}, 1)}
		m.operations[userID] = op
	}
	op.refs++
	m.mu.Unlock()

	releaseRef := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		op.refs--
		if op.refs == 0 {
			delete(m.operations, userID)
		}
	}
	// 等待中的请求也计数，取消或释放后才允许回收这把锁。
	select {
	case op.busy <- struct{}{}:
		return func() { <-op.busy; releaseRef() }, nil
	case <-ctx.Done():
		releaseRef()
		return nil, ctx.Err()
	}
}

// replace 登记新连接并清理旧连接，返回需要在锁外关闭的连接。
func (m *Manager) replace(userID uint64, sessionID string, conn *ws.Conn, outgoing chan<- matchMessage) []*ws.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.connections[userID]
	var detached []*ws.Conn
	if old.conn != nil {
		detached = m.detachConnection(matchParticipant{userID: userID, conn: old.conn})
	}
	m.connections[userID] = registration{sessionID: sessionID, conn: conn, outgoing: outgoing}
	return detached
}

// DetachSession 按用户和会话摘除连接，调用方在释放协调锁后关闭返回的连接。
func (m *Manager) DetachSession(userID uint64, sessionID string) []*ws.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.connections[userID]
	if !ok || current.sessionID != sessionID {
		return nil
	}
	return m.detachConnection(matchParticipant{userID: userID, conn: current.conn})
}

// remove 清理退出连接，并返回需要额外关闭的慢连接。
func (m *Manager) remove(userID uint64, conn *ws.Conn) []*ws.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 旧连接可能晚于替换完成才退出，不得移除新连接的登记。
	if m.connections[userID].conn != conn {
		return nil
	}
	return m.removeConnection(matchParticipant{userID: userID, conn: conn})
}
