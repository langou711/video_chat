package webrtc

import (
	"encoding/json"
	"strings"
)

const (
	OfferType          = "webrtc_offer"
	OfferRejectedType  = "webrtc_offer_rejected"
	AnswerType         = "webrtc_answer"
	AnswerRejectedType = "webrtc_answer_rejected"
	MaxSDPMessageBytes = 64 * 1024
)

type SDPMessage struct {
	Type    string `json:"type"`
	MatchID string `json:"match_id"`
	SDP     string `json:"sdp"`
}

// ParseSDPMessage 校验 Offer 和 Answer 的字段，空白检查保留 SDP 原文。
func ParseSDPMessage(data []byte) *SDPMessage {
	var message SDPMessage
	if json.Unmarshal(data, &message) != nil || (message.Type != OfferType && message.Type != AnswerType) ||
		message.MatchID == "" || strings.TrimSpace(message.SDP) == "" {
		return nil
	}
	return &message
}
