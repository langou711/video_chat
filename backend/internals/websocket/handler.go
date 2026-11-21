package websocket

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"example.com/random-video-chat/backend/internals/auth"
	"example.com/random-video-chat/backend/internals/cache"
	"example.com/random-video-chat/backend/internals/webrtc"
	"github.com/gin-gonic/gin"
	ws "github.com/gorilla/websocket"
)

const (
	authTimeout  = 5 * time.Second
	redisTimeout = 2 * time.Second
	writeTimeout = time.Second
	pingInterval = 20 * time.Second
	pongTimeout  = 60 * time.Second
	// 认证消息只包含类型和令牌，限制读取大小，避免未认证连接无限占用内存。
	authReadLimit  = 64 * 1024
	matchReadLimit = 4 * 1024
	matchQueueSize = 16
)

var errAuth = errors.New("websocket authentication failed")

type Handler struct {
	issuer       *auth.Issuer
	sessions     *cache.Sessions
	manager      *Manager
	upgrader     ws.Upgrader
	pingInterval time.Duration
	pongTimeout  time.Duration
}

func NewHandler(issuer *auth.Issuer, sessions *cache.Sessions, manager *Manager) *Handler {
	return &Handler{
		issuer: issuer, sessions: sessions, manager: manager,
		// CheckOrigin 保持 nil，沿用 Gorilla 默认同源检查。
		upgrader:     ws.Upgrader{HandshakeTimeout: authTimeout},
		pingInterval: pingInterval,
		pongTimeout:  pongTimeout,
	}
}

func (h *Handler) Handle(c *gin.Context) {
	conn, err := h.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(authReadLimit)
	if err := conn.SetReadDeadline(time.Now().Add(authTimeout)); err != nil {
		authError(conn)
		return
	}
	userID, access, err := h.readAuth(conn)
	if err != nil {
		authError(conn)
		return
	}
	// 认证期限只用于首条消息，不能留在后续读取循环中。
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		authError(conn)
		return
	}
	conn.SetReadLimit(0)
	outgoing := make(chan matchMessage, matchQueueSize)
	detached, err := h.register(c.Request.Context(), userID, access, conn, outgoing)
	if err != nil {
		authError(conn)
		return
	}
	var stopWriter, writerDone chan struct{}
	defer func() {
		closeConnections(h.manager.remove(userID, conn))
		if stopWriter != nil {
			close(stopWriter)
			<-writerDone
		}
	}()
	// 连接登记和账号协调锁均已释放，随后才关闭摘除的连接。
	closeConnections(detached)
	if err := writeJSON(conn, struct {
		Type string `json:"type"`
	}{Type: "auth_ok"}); err != nil {
		return
	}
	if err := conn.SetReadDeadline(time.Now().Add(h.pongTimeout)); err != nil {
		return
	}
	// Pong 回调在 Handler 的读取过程中执行，读期限由同一个 goroutine 设置。
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(h.pongTimeout))
	})
	stopWriter, writerDone = make(chan struct{}), make(chan struct{})
	go h.writeMessages(userID, conn, outgoing, stopWriter, writerDone)

	for {
		kind, reader, err := conn.NextReader()
		if err != nil {
			return
		}
		request, err := readMatchRequest(kind, reader)
		if err != nil {
			return
		}
		var failed []*ws.Conn
		switch request.Type {
		case "match_start":
			failed = h.manager.startMatch(userID, conn)
		case "match_cancel":
			var ticketID string
			if err := json.Unmarshal(request.TicketID, &ticketID); err != nil {
				ticketID = ""
			}
			failed = h.manager.cancelMatch(userID, conn, ticketID)
		case "match_end":
			var matchID string
			if err := json.Unmarshal(request.MatchID, &matchID); err != nil {
				matchID = ""
			}
			failed = h.manager.endMatch(userID, conn, matchID)
		case webrtc.OfferType, webrtc.AnswerType:
			failed = h.manager.forwardSDP(userID, conn, request.Type, request.sdp)
		case webrtc.ICECandidateType:
			failed = h.manager.forwardICECandidate(userID, conn, request.ice)
		}
		closeConnections(failed)
	}
}

func closeConnections(connections []*ws.Conn) {
	for _, conn := range connections {
		conn.Close()
	}
}

type matchRequest struct {
	Type     string          `json:"type"`
	TicketID json.RawMessage `json:"ticket_id"`
	MatchID  json.RawMessage `json:"match_id"`
	sdp      *webrtc.SDPMessage
	ice      *webrtc.ICECandidateMessage
}

func readMatchRequest(kind int, reader io.Reader) (matchRequest, error) {
	if kind != ws.TextMessage {
		_, err := io.Copy(io.Discard, reader)
		return matchRequest{}, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, webrtc.MaxSDPMessageBytes+1))
	if err != nil {
		return matchRequest{}, err
	}
	if len(data) > webrtc.MaxSDPMessageBytes {
		_, err := io.Copy(io.Discard, reader)
		return matchRequest{}, err
	}
	var request matchRequest
	if err := json.Unmarshal(data, &request); err != nil {
		return matchRequest{}, nil
	}
	// Offer 和 Answer 使用更高的上限，既有控制消息保留原限制。
	if request.Type == webrtc.OfferType || request.Type == webrtc.AnswerType {
		request.sdp = webrtc.ParseSDPMessage(data)
	} else if len(data) > matchReadLimit {
		return matchRequest{}, nil
	} else if request.Type == webrtc.ICECandidateType {
		request.ice = webrtc.ParseICECandidate(data)
	}
	return request, nil
}

// writeMessages 在 auth_ok 以后独占应用消息写入，沿用同一个协程发送心跳。
func (h *Handler) writeMessages(userID uint64, conn *ws.Conn, outgoing <-chan matchMessage, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(h.pingInterval)
	defer ticker.Stop()
	for {
		// 读循环退出后，无需继续发送队列中尚未写出的消息。
		select {
		case <-stop:
			return
		default:
		}
		var err error
		select {
		case <-stop:
			return
		case <-ticker.C:
			err = conn.WriteControl(ws.PingMessage, nil, time.Now().Add(writeTimeout))
		case message := <-outgoing:
			err = writeJSON(conn, message)
		}
		if err != nil {
			detached := h.manager.remove(userID, conn)
			conn.Close() // 唤醒 Handler 的读循环。
			closeConnections(detached)
			return
		}
	}
}

func (h *Handler) readAuth(conn *ws.Conn) (uint64, string, error) {
	messageType, data, err := conn.ReadMessage()
	if err != nil {
		return 0, "", err
	}
	var message struct {
		Type        string `json:"type"`
		AccessToken string `json:"access_token"`
	}
	if messageType != ws.TextMessage || json.Unmarshal(data, &message) != nil || message.Type != "auth" || message.AccessToken == "" {
		return 0, "", errAuth
	}
	userID, err := h.issuer.ParseAccess(message.AccessToken)
	if err != nil {
		return 0, "", err
	}
	return userID, message.AccessToken, nil
}

func (h *Handler) register(parent context.Context, userID uint64, access string, conn *ws.Conn, outgoing chan<- matchMessage) ([]*ws.Conn, error) {
	ctx, cancel := context.WithTimeout(parent, redisTimeout)
	defer cancel()
	unlock, err := h.manager.LockUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	// 校验与登记之间持有同账号协调锁，登出不能越过登记撤销同一会话。
	sessionID, err := h.sessions.ValidateAccessSession(ctx, userID, access)
	if err != nil || ctx.Err() != nil {
		return nil, errAuth
	}
	return h.manager.replace(userID, sessionID, conn, outgoing), nil
}

func authError(conn *ws.Conn) {
	// 只返回固定错误；即使对端不可写也会在写入期限后退出并关闭连接。
	_ = writeJSON(conn, struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}{Type: "auth_error", Message: "认证失败"})
}

func writeJSON(conn *ws.Conn, value any) error {
	if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return err
	}
	return conn.WriteJSON(value)
}
