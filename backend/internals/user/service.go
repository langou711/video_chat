package user

import (
	"context"
	"errors"
	"strings"

	"example.com/random-video-chat/backend/internals/cache"
	"example.com/random-video-chat/backend/internals/websocket"
	ws "github.com/gorilla/websocket"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var ErrInvalidInput = errors.New("用户名或密码不符合要求")

var ErrInvalidCredentials = errors.New("用户名或密码错误")
var ErrSessionUnavailable = errors.New("会话服务不可用")
var ErrInvalidSession = errors.New("未登录或登录已失效")
var ErrUserNotFound = errors.New("用户不存在")

type tokenIssuer interface {
	Issue(uint64) (string, string, error)
}
type Service struct {
	repo        *Repo
	issuer      tokenIssuer
	sessions    *cache.Sessions
	connections *websocket.Manager
	locks       userLocks
}

func NewService(repo *Repo) *Service { return &Service{repo: repo} }

// Info 只读取公开资料，不获取用户锁，也不依赖令牌或会话存储。
func (s *Service) Info(ctx context.Context, userID uint64) (User, error) {
	if userID == 0 {
		return User{}, ErrInvalidInput
	}
	u, err := s.repo.FindInfo(ctx, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return User{}, ErrUserNotFound
	}
	return u, err
}

// NewLoginService 复用注册 Repo，并注入令牌、会话与连接依赖。
func NewLoginService(repo *Repo, issuer tokenIssuer, sessions *cache.Sessions, connections *websocket.Manager) *Service {
	return &Service{repo: repo, issuer: issuer, sessions: sessions, connections: connections}
}

// Logout 在 Redis 确认撤销后关闭对应连接，网络关闭在协调锁外进行。
func (s *Service) Logout(ctx context.Context, userID uint64, access string) error {
	if userID == 0 || access == "" {
		return ErrInvalidSession
	}
	detached, err := s.revokeSession(ctx, userID, access)
	if errors.Is(err, cache.ErrInvalidAccess) {
		return ErrInvalidSession
	}
	if err != nil {
		return ErrSessionUnavailable
	}
	for _, conn := range detached {
		conn.Close()
	}
	return nil
}

func (s *Service) revokeSession(ctx context.Context, userID uint64, access string) ([]*ws.Conn, error) {
	unlock, err := s.connections.LockUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	sessionID, err := s.sessions.Logout(ctx, userID, access)
	if err != nil {
		return nil, err
	}
	return s.connections.DetachSession(userID, sessionID), nil
}

// Refresh 不访问账号仓储，也不要求 access 有效；会话校验和替换由 Redis 条件事务保护。
func (s *Service) Refresh(ctx context.Context, userID uint64, oldRefresh string) (string, string, error) {
	if userID == 0 || oldRefresh == "" {
		return "", "", ErrInvalidInput
	}
	var signingErr error
	access, refresh, err := s.sessions.Rotate(ctx, userID, oldRefresh, func() (string, string, error) {
		var access, refresh string
		access, refresh, signingErr = s.issuer.Issue(userID)
		return access, refresh, signingErr
	})
	if signingErr != nil {
		return "", "", signingErr
	}
	if errors.Is(err, cache.ErrInvalidRefresh) {
		return "", "", ErrInvalidSession
	}
	if err != nil {
		return "", "", ErrSessionUnavailable
	}
	return access, refresh, nil
}

func (s *Service) Login(ctx context.Context, username, password string) (string, string, error) {
	username = strings.ReplaceAll(username, " ", "")
	if len(username) == 0 || len(username) > 30 || !validPassword(password) {
		return "", "", ErrInvalidInput
	}
	u, unlock, err := s.lockCredentials(ctx, username)
	if err != nil {
		return "", "", err
	}
	var detached []*ws.Conn
	defer func() {
		unlock()
		// 会话协调锁已先释放，随后关闭旧连接和可能被摘除的慢连接。
		for _, conn := range detached {
			conn.Close()
		}
	}()
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return "", "", ErrInvalidCredentials
		}
		return "", "", err
	}
	access, refresh, err := s.issuer.Issue(u.ID)
	if err != nil {
		return "", "", err
	}
	unlockSession, err := s.connections.LockUser(ctx, u.ID)
	if err != nil {
		return "", "", ErrSessionUnavailable
	}
	defer unlockSession()
	oldSID, err := s.sessions.Replace(ctx, u.ID, access, refresh)
	if err != nil {
		return "", "", ErrSessionUnavailable
	}
	if oldSID != "" {
		detached = s.connections.DetachSession(u.ID, oldSID)
	}
	return access, refresh, nil
}

func (s *Service) Register(ctx context.Context, username, password, confirmPassword string) error {
	// 只删除普通空格，其他字符保持原样，长度按字节计算。
	username = strings.ReplaceAll(username, " ", "")
	if len(username) == 0 || len(username) > 30 || !validPassword(password) {
		return ErrInvalidInput
	}
	if password != confirmPassword {
		return ErrInvalidInput
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.repo.Create(ctx, username, string(hash))
}

func (s *Service) ChangePassword(ctx context.Context, username, oldPassword, newPassword, confirmPassword string) error {
	username = strings.ReplaceAll(username, " ", "")
	if len(username) == 0 || len(username) > 30 || !validPassword(oldPassword) || !validPassword(newPassword) || newPassword != confirmPassword {
		return ErrInvalidInput
	}
	u, unlock, err := s.lockCredentials(ctx, username)
	if err != nil {
		return err
	}
	defer unlock()
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(oldPassword)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return ErrInvalidCredentials
		}
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	// 必须先撤销会话。密码更新失败也不恢复令牌，这不是跨存储事务。
	if err := s.sessions.Clear(ctx, u.ID); err != nil {
		return ErrSessionUnavailable
	}
	return s.repo.UpdatePassword(ctx, u.ID, string(hash))
}

func (s *Service) ChangeName(ctx context.Context, userID uint64, newUsername string) error {
	newUsername = strings.ReplaceAll(newUsername, " ", "")
	if userID == 0 || len(newUsername) == 0 || len(newUsername) > 30 {
		return ErrInvalidInput
	}
	current, err := s.repo.FindUsername(ctx, userID)
	if err != nil {
		return err
	}
	if current == newUsername {
		return nil
	}
	// 不预查新名字是否被占用，唯一性由数据库约束保证。
	rows, err := s.repo.UpdateUsername(ctx, userID, newUsername)
	if err != nil {
		return err
	}
	if rows == 1 {
		return nil
	}
	if rows == 0 {
		// MySQL 可能按实际变化计数；仅当目标用户仍存在且名称正确时视为成功。
		current, err = s.repo.FindUsername(ctx, userID)
		if err != nil {
			return err
		}
		if current == newUsername {
			return nil
		}
	}
	return errors.New("username update did not affect target user")
}

// ChangeBio 原样保存文本，不加业务锁，也不写入会话或签发令牌。
func (s *Service) ChangeBio(ctx context.Context, userID uint64, bio string) error {
	if userID == 0 || len(bio) > 100 {
		return ErrInvalidInput
	}
	rows, err := s.repo.UpdateBio(ctx, userID, bio)
	if err != nil {
		return err
	}
	if rows == 1 {
		return nil
	}
	if rows == 0 {
		// 重复提交可能没有实际变化，但必须确认目标存在且已保存相同内容。
		current, err := s.repo.FindBio(ctx, userID)
		if err != nil {
			return err
		}
		if current == bio {
			return nil
		}
	}
	return errors.New("bio update did not affect target user")
}

// validPassword 与注册、登录共用同一规则，不裁剪或修改密码字符。
func validPassword(password string) bool {
	if len(password) < 6 || len(password) > 60 {
		return false
	}
	for i := range len(password) {
		if password[i] < 0x21 || password[i] > 0x7e {
			return false
		}
	}
	return true
}

// lockCredentials 第一次查询仅定位锁；验证必须使用获得锁后重读的凭据。
// 成功时调用方持有用户锁，必须在验证及后续写入结束后调用 unlock。
func (s *Service) lockCredentials(ctx context.Context, username string) (User, func(), error) {
	initial, err := s.repo.FindCredentials(ctx, username)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = ErrInvalidCredentials
		}
		return User{}, nil, err
	}
	unlock := s.locks.lock(initial.ID)
	current, err := s.repo.FindCredentials(ctx, username)
	if err != nil || current.ID == 0 || current.ID != initial.ID {
		unlock()
		if err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
			err = ErrInvalidCredentials
		}
		return User{}, nil, err
	}
	return current, unlock, nil
}
