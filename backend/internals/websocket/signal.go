package websocket

import (
	"example.com/random-video-chat/backend/internals/webrtc"
	ws "github.com/gorilla/websocket"
)

// forwardSDP 在状态锁内核对双方连接、配对和角色，并按入队结果更新配对状态。
func (m *Manager) forwardSDP(userID uint64, conn *ws.Conn, messageType string, message *webrtc.SDPMessage) []*ws.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.connections[userID].conn != conn {
		return nil
	}
	self := matchParticipant{userID: userID, conn: conn}
	isAnswer := messageType == webrtc.AnswerType
	rejection := matchMessage{Type: webrtc.OfferRejectedType, Reason: "invalid_offer"}
	if isAnswer {
		rejection = matchMessage{Type: webrtc.AnswerRejectedType, Reason: "invalid_answer"}
	}
	if message == nil {
		return m.queueMatchNotice(self, rejection)
	}

	rejection.MatchID, rejection.Reason = message.MatchID, "match_not_found"
	pair, peer := m.currentSignalPair(conn, message.MatchID)
	if pair == nil {
		return m.queueMatchNotice(self, rejection)
	}
	switch {
	case isAnswer && pair.first != self:
		rejection.Reason = "not_responder"
	case isAnswer && !pair.offerQueued:
		rejection.Reason = "offer_required"
	case !isAnswer && pair.second != self:
		rejection.Reason = "not_initiator"
	default:
		outgoing := matchMessage{Type: messageType, MatchID: message.MatchID, SDP: message.SDP}
		if !m.tryQueueMatchNotice(peer, outgoing) {
			return m.detachConnection(peer)
		}
		if !isAnswer {
			pair.offerQueued = true
		}
		return nil
	}
	return m.queueMatchNotice(self, rejection)
}

// forwardICECandidate 允许配对中的双方转发候选，候选顺序由现有发送队列保持。
func (m *Manager) forwardICECandidate(userID uint64, conn *ws.Conn, message *webrtc.ICECandidateMessage) []*ws.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.connections[userID].conn != conn {
		return nil
	}
	self := matchParticipant{userID: userID, conn: conn}
	if message == nil {
		return m.queueMatchNotice(self, matchMessage{Type: webrtc.ICECandidateRejectedType, Reason: "invalid_candidate"})
	}
	pair, peer := m.currentSignalPair(conn, message.MatchID)
	if pair == nil {
		return m.queueMatchNotice(self, matchMessage{
			Type: webrtc.ICECandidateRejectedType, MatchID: message.MatchID, Reason: "match_not_found",
		})
	}
	return m.queueMatchNotice(peer, matchMessage{
		Type: webrtc.ICECandidateType, MatchID: message.MatchID, Candidate: message.Candidate,
	})
}

// currentSignalPair 由持有 Manager.mu 且已经确认发送连接的信令处理调用。
func (m *Manager) currentSignalPair(conn *ws.Conn, matchID string) (*matchPair, matchParticipant) {
	pair := m.matches[conn]
	if pair == nil || pair.id != matchID {
		return nil, matchParticipant{}
	}
	peer := pair.peerOf(conn)
	if m.connections[peer.userID].conn != peer.conn {
		return nil, matchParticipant{}
	}
	return pair, peer
}
