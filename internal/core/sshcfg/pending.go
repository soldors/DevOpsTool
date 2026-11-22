package sshcfg

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"opstool/internal/core"
)

// PendingConfirmation 把一次探查的待确认指纹绑定到主机、端口与令牌（G34）。
//
// 语义（冻结）：
//   - 令牌一次性：确认或取消后即失效；同一主机的再次探查会使旧令牌作废
//     （老确认与竞争确认无法授权）；
//   - 令牌绑定其自身的主机与指纹，确认操作不接受主机参数（主机切换无法借道）；
//   - 待确认指纹与已存记录不符（changed）时，普通确认被拒绝，
//     必须走独立的人工核验路径 ConfirmPendingAfterReview；
//   - 待确认状态只保存在内存中（重启后探查作废），持久化仅记录已确认结果。
type PendingConfirmation struct {
	Token       string     `json:"token"`
	Host        string     `json:"host"`
	Port        int        `json:"port"`
	Algorithm   string     `json:"algorithm"`
	Fingerprint string     `json:"fingerprint"`
	State       TrustState `json:"state"` // unknown / changed（相对已存记录）
	InspectedAt time.Time  `json:"inspectedAt"`
}

type pendingEntry struct {
	info      PendingConfirmation
	canceled  bool
	discarded bool // 被更新的探查取代
}

// BeginConfirm 登记一次待确认指纹并返回令牌。同主机旧令牌自动作废。
// 指纹与已存记录不符时 State=changed（普通确认被拒绝）。
func (s *Store) BeginConfirm(host string, port int, algorithm, fingerprint string) (PendingConfirmation, error) {
	if host == "" || algorithm == "" || fingerprint == "" {
		return PendingConfirmation{}, core.NewError(core.ErrInvalid, "sshcfg.begin",
			"主机、算法与指纹不能为空", nil)
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return PendingConfirmation{}, core.NewError(core.ErrInternal, "sshcfg.begin",
			"生成确认令牌失败", err)
	}
	key := NormalizeHost(host, port)
	s.mu.Lock()
	defer s.mu.Unlock()
	state := TrustUnknown
	if rec, ok := s.records[key]; ok {
		if rec.Algorithm != algorithm || rec.Fingerprint != fingerprint {
			state = TrustChanged
		} else {
			// 与已确认记录一致：无需确认，直接返回 confirmed 状态。
			return PendingConfirmation{
				Token: hex.EncodeToString(token), Host: key, Port: port,
				Algorithm: algorithm, Fingerprint: fingerprint,
				State: TrustConfirmed, InspectedAt: time.Now().UTC(),
			}, nil
		}
	}
	// 作废同主机旧待确认项（竞争确认防护）。
	for k, pe := range s.pendings {
		if pe.info.Host == key {
			pe.discarded = true
			s.pendings[k] = pe
		}
	}
	info := PendingConfirmation{
		Token:       hex.EncodeToString(token),
		Host:        key,
		Port:        port,
		Algorithm:   algorithm,
		Fingerprint: fingerprint,
		State:       state,
		InspectedAt: time.Now().UTC(),
	}
	if s.pendings == nil {
		s.pendings = make(map[string]pendingEntry)
	}
	s.pendings[info.Token] = pendingEntry{info: info}
	return info, nil
}

// PendingByToken 查询待确认项；不存在或已失效返回 false。
func (s *Store) PendingByToken(token string) (PendingConfirmation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pe, ok := s.pendings[token]
	if !ok || pe.canceled || pe.discarded {
		return PendingConfirmation{}, false
	}
	return pe.info, true
}

// CancelPending 取消待确认项（用户取消对话框）。取消后确认无法授权。
func (s *Store) CancelPending(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pe, ok := s.pendings[token]
	if !ok {
		return core.NewError(core.ErrNotFound, "sshcfg.cancel", "确认令牌不存在", nil)
	}
	pe.canceled = true
	s.pendings[token] = pe
	return nil
}

// ConfirmPending 以令牌确认首次指纹（仅 unknown 状态）。成功后返回记录。
func (s *Store) ConfirmPending(token string) (Record, error) {
	return s.confirmPending(token, false)
}

// ConfirmPendingAfterReview 人工核验后确认变更指纹（changed 状态专用路径）。
// 记录保留 ReConfirmed 标记供审计展示。
func (s *Store) ConfirmPendingAfterReview(token string) (Record, error) {
	return s.confirmPending(token, true)
}

func (s *Store) confirmPending(token string, review bool) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pe, ok := s.pendings[token]
	if !ok {
		return Record{}, core.NewError(core.ErrNotFound, "sshcfg.confirm", "确认令牌不存在", nil)
	}
	if pe.canceled {
		return Record{}, core.NewError(core.ErrState, "sshcfg.confirm",
			"确认已被用户取消，请重新探查", nil)
	}
	if pe.discarded {
		return Record{}, core.NewError(core.ErrState, "sshcfg.confirm",
			"确认已被更新的探查取代，请使用最新确认", nil)
	}
	info := pe.info
	if info.State == TrustChanged && !review {
		return Record{}, core.NewError(core.ErrHostKey, "sshcfg.confirm",
			"主机指纹与已确认记录不符，已阻断；请经人工核验流程处理", nil)
	}
	record := Record{
		Host:        info.Host,
		Algorithm:   info.Algorithm,
		Fingerprint: info.Fingerprint,
		AddedAt:     time.Now().UTC().Truncate(time.Second),
		ReConfirmed: info.State == TrustChanged,
	}
	next := clone(s.records)
	next[record.Host] = record
	if err := s.writeAll(next); err != nil {
		return Record{}, err
	}
	s.records = next
	delete(s.pendings, token)
	return record, nil
}

// DiscardPending 静默丢弃令牌（目标切换语义）：不产生取消痕迹，
// 后续确认无法授权。幂等。
func (s *Store) DiscardPending(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pe, ok := s.pendings[token]; ok {
		pe.discarded = true
		s.pendings[token] = pe
	}
}

// DiscardHostPending 丢弃指定主机的全部待确认项（G64：目标切换时调用）。
func (s *Store) DiscardHostPending(host string, port int) {
	key := NormalizeHost(host, port)
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, pe := range s.pendings {
		if pe.info.Host == key {
			pe.discarded = true
			s.pendings[token] = pe
		}
	}
}

// DiscardAllPendings 丢弃全部待确认项（G64：窗口结束/会话关闭时调用）。
func (s *Store) DiscardAllPendings() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, pe := range s.pendings {
		pe.discarded = true
		s.pendings[token] = pe
	}
}
