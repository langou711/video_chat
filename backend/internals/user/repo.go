package user

import (
	"context"
	"errors"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

var ErrUsernameTaken = errors.New("用户名已存在")

type Repo struct{ db *gorm.DB }

func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

// FindInfo 按 ID 查询公开字段，不读取密码哈希。
func (r *Repo) FindInfo(ctx context.Context, userID uint64) (User, error) {
	var u User
	err := r.db.WithContext(ctx).Select("id", "username", "bio").Where("id = ?", userID).Take(&u).Error
	return u, err
}

func (r *Repo) FindBio(ctx context.Context, userID uint64) (string, error) {
	var u User
	err := r.db.WithContext(ctx).Select("bio").Where("id = ?", userID).Take(&u).Error
	return u.Bio, err
}

// UpdateBio 只按可信 ID 更新 bio；单列 Update 会写入空字符串，不忽略零值。
func (r *Repo) UpdateBio(ctx context.Context, userID uint64, bio string) (int64, error) {
	result := r.db.WithContext(ctx).Model(&User{}).Where("id = ?", userID).Update("bio", bio)
	return result.RowsAffected, result.Error
}

func (r *Repo) FindUsername(ctx context.Context, userID uint64) (string, error) {
	var u User
	err := r.db.WithContext(ctx).Select("username").Where("id = ?", userID).Take(&u).Error
	return u.Username, err
}

// UpdateUsername 仅更新可信用户 ID 对应的 username，复用注册的重复键错误映射。
func (r *Repo) UpdateUsername(ctx context.Context, userID uint64, username string) (int64, error) {
	result := r.db.WithContext(ctx).Model(&User{}).Where("id = ?", userID).Update("username", username)
	return result.RowsAffected, usernameWriteError(result.Error)
}

// UpdatePassword 只更新目标用户的密码哈希，不读取或处理 Redis 会话。
func (r *Repo) UpdatePassword(ctx context.Context, userID uint64, passwordHash string) error {
	result := r.db.WithContext(ctx).Model(&User{}).Where("id = ?", userID).Update("password_hash", passwordHash)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// FindCredentials 依赖 users.username 的二进制列保证大小写敏感。
func (r *Repo) FindCredentials(ctx context.Context, username string) (User, error) {
	var u User
	err := r.db.WithContext(ctx).Select("id", "password_hash").Where("username = ?", username).Take(&u).Error
	return u, err
}

func (r *Repo) Create(ctx context.Context, username, passwordHash string) error {
	err := r.db.WithContext(ctx).Create(&User{Username: username, PasswordHash: passwordHash}).Error
	return usernameWriteError(err)
}

func usernameWriteError(err error) error {
	var mysqlErr *mysql.MySQLError
	if errors.Is(err, gorm.ErrDuplicatedKey) || (errors.As(err, &mysqlErr) && mysqlErr.Number == 1062) {
		return ErrUsernameTaken
	}
	return err
}
