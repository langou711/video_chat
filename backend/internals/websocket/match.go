package websocket

import (
	"crypto/rand"
	"encoding/json"
	"strconv"

	ws "github.com/gorilla/websocket"
)

type matchMessage struct {
	Type          string          `json:"type"`
	TicketID      string          `json:"ticket_id,omitempty"`
	MatchID       string          `json:"match_id,omitempty"`
	PeerUserID    string          `json:"peer_user_id,omitempty"`
	Initiator     *bool           `json:"initiator,omitempty"`
	EndedByUserID string          `json:"ended_by_user_id,omitempty"`
	Reason        string          `json:"reason,omitempty"`
	SDP           string          `json:"sdp,omitempty"`
	Candidate     json.RawMessage `json:"candidate,omitempty"`
}

type matchParticipant struct {
	userID uint64
	conn   *ws.Conn
}

type matchTicket struct {
	id    string
	owner matchParticipant
}

type matchPair struct {
	id            string
	ticketID      string // first 等待时的编号，随配对一起清理。
	first, second matchParticipant
	offerQueued   bool // 本次配对的 Offer 已进入应答方的发送队列。
}

// startMatch 一次性核对连接、更新等待与配对状态，并按同一顺序放入发送队列。
// 返回发送队列已满的连接，由调用方在锁外关闭。
func (m *Manager) startMatch(userID uint64, conn *ws.Conn) []*ws.Conn {
	id := rand.Text()
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.connections[userID]
	if current.conn != conn {
		return nil
	}
	self := matchParticipant{userID: userID, conn: conn}
	if pair := m.matches[conn]; pair != nil {
		return m.queueMatchNotice(self, pair.messageFor(self))
	}

	waiting := m.waiting
	if waiting != nil && m.connections[waiting.owner.userID].conn != waiting.owner.conn {
		m.waiting = nil
		waiting = nil
	}
	if waiting == nil || waiting.owner == self {
		return m.queueWaiting(self, id)
	}

	waiterQueue := m.connections[waiting.owner.userID].outgoing
	joinerQueue := current.outgoing
	waiterFull := len(waiterQueue) == cap(waiterQueue)
	joinerFull := len(joinerQueue) == cap(joinerQueue)
	var failed []*ws.Conn
	if waiterFull {
		failed = m.detachConnection(waiting.owner)
	}
	if joinerFull {
		return append(failed, m.detachConnection(self)...)
	}
	if len(failed) > 0 {
		return append(failed, m.queueWaiting(self, id)...)
	}

	// 只有持锁的生产者可以入队，写协程只取出消息。确认的空位在本次提交中可用。
	m.waiting = nil
	pair := &matchPair{id: id, ticketID: waiting.id, first: waiting.owner, second: self}
	m.matches[pair.first.conn] = pair
	m.matches[pair.second.conn] = pair
	waiterQueue <- pair.messageFor(pair.first)
	joinerQueue <- pair.messageFor(pair.second)
	return nil
}

func (m *Manager) queueWaiting(self matchParticipant, id string) []*ws.Conn {
	if m.waiting == nil {
		m.waiting = &matchTicket{id: id, owner: self}
	}
	return m.queueMatchNotice(self, matchMessage{Type: "match_waiting", TicketID: m.waiting.id})
}

// cancelMatch 与配对共用状态锁。核对等待归属后才清理，结果在锁内按状态变化顺序入队。
func (m *Manager) cancelMatch(userID uint64, conn *ws.Conn, ticketID string) []*ws.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.connections[userID].conn != conn {
		return nil
	}
	self := matchParticipant{userID: userID, conn: conn}
	waiting, pair := m.waiting, m.matches[conn]
	message := matchMessage{Type: "match_cancel_rejected", TicketID: ticketID}
	switch {
	case ticketID == "":
		message.Reason = "invalid_ticket"
	case waiting != nil && waiting.owner == self && waiting.id == ticketID:
		m.waiting = nil
		message.Type = "match_cancelled"
	case pair != nil && pair.first == self && pair.ticketID == ticketID:
		message.Reason = "already_matched"
	default:
		message.Reason = "ticket_not_found"
	}
	return m.queueMatchNotice(self, message)
}

// endMatch 在状态锁内结束指定配对并入队通知，满队列由 Handler 在锁外关连接。
func (m *Manager) endMatch(userID uint64, conn *ws.Conn, matchID string) []*ws.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.connections[userID].conn != conn {
		return nil
	}
	self := matchParticipant{userID: userID, conn: conn}
	if matchID == "" {
		return m.queueMatchNotice(self, matchMessage{Type: "match_end_rejected", Reason: "invalid_match_id"})
	}
	pair := m.matches[conn]
	if pair == nil || pair.id != matchID {
		return m.queueMatchNotice(self, matchMessage{Type: "match_end_rejected", MatchID: matchID, Reason: "match_not_found"})
	}

	// 先清除双方占用。即使一方队列满，另一方仍能收到结束通知。
	m.clearMatchState(conn)
	message := matchMessage{Type: "match_ended", MatchID: pair.id, EndedByUserID: strconv.FormatUint(userID, 10)}
	failed := m.queueMatchNotice(pair.first, message)
	return append(failed, m.queueMatchNotice(pair.second, message)...)
}

func (p *matchPair) messageFor(recipient matchParticipant) matchMessage {
	initiator := p.second == recipient
	return matchMessage{
		Type: "match_found", MatchID: p.id, PeerUserID: strconv.FormatUint(p.peerOf(recipient.conn).userID, 10),
		Initiator: &initiator,
	}
}

func (p *matchPair) peerOf(conn *ws.Conn) matchParticipant {
	if p.first.conn == conn {
		return p.second
	}
	return p.first
}

// queueMatchNotice 在状态锁内只尝试给一条连接入队，队列满时清理该连接。
func (m *Manager) queueMatchNotice(recipient matchParticipant, message matchMessage) []*ws.Conn {
	if m.tryQueueMatchNotice(recipient, message) {
		return nil
	}
	return m.detachConnection(recipient)
}

func (m *Manager) tryQueueMatchNotice(recipient matchParticipant, message matchMessage) bool {
	select {
	case m.connections[recipient.userID].outgoing <- message:
		return true
	default:
		return false
	}
}

// detachConnection 摘除登记，返回调用方需要在锁外关闭的全部连接。
func (m *Manager) detachConnection(participant matchParticipant) []*ws.Conn {
	return append([]*ws.Conn{participant.conn}, m.removeConnection(participant)...)
}

// removeConnection 在状态锁内处理确认退出的当前连接。原对端队列满时也摘除它。
func (m *Manager) removeConnection(participant matchParticipant) []*ws.Conn {
	delete(m.connections, participant.userID)
	pair := m.clearMatchState(participant.conn)
	if pair == nil {
		return nil
	}
	peer := pair.peerOf(participant.conn)
	if m.connections[peer.userID].conn != peer.conn {
		return nil
	}
	message := matchMessage{
		Type: "match_ended", MatchID: pair.id, Reason: "peer_disconnected",
		EndedByUserID: strconv.FormatUint(participant.userID, 10),
	}
	if m.tryQueueMatchNotice(peer, message) {
		return nil
	}
	// 原配对已清理，此连接也没有等待记录，只需摘除连接登记。
	delete(m.connections, peer.userID)
	return []*ws.Conn{peer.conn}
}

// clearMatchState 在状态锁内按具体连接回收等待或配对，旧连接退出不影响新连接。
func (m *Manager) clearMatchState(conn *ws.Conn) *matchPair {
	if m.waiting != nil && m.waiting.owner.conn == conn {
		m.waiting = nil
	}
	pair := m.matches[conn]
	if pair != nil {
		delete(m.matches, pair.first.conn)
		delete(m.matches, pair.second.conn)
	}
	return pair
}
