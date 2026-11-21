package webrtc

import "encoding/json"

const (
	ICECandidateType         = "webrtc_ice_candidate"
	ICECandidateRejectedType = "webrtc_ice_candidate_rejected"
)

type ICECandidateMessage struct {
	Type      string          `json:"type"`
	MatchID   string          `json:"match_id"`
	Candidate json.RawMessage `json:"candidate"`
}

// ParseICECandidate 只校验必需字段，保留原候选对象供对端使用。
func ParseICECandidate(data []byte) *ICECandidateMessage {
	var message ICECandidateMessage
	if json.Unmarshal(data, &message) != nil || message.Type != ICECandidateType || message.MatchID == "" {
		return nil
	}
	var fields struct {
		Candidate *string `json:"candidate"`
	}
	// 指针区分空字符串的结束标记和缺失、null 的无效字段。
	if json.Unmarshal(message.Candidate, &fields) != nil || fields.Candidate == nil {
		return nil
	}
	return &message
}
