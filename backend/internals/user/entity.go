package user

// User 包含账号及简介的持久化字段。
// 用户名以二进制字节比较；实际建表须先审查对应 SQL。
type User struct {
	ID           uint64 `gorm:"primaryKey;autoIncrement"`
	Username     string `gorm:"type:varbinary(30);not null;uniqueIndex:ux_users_username"`
	PasswordHash string `gorm:"type:varchar(60);not null"`
	// VARCHAR 按字符提供存储容量，简介的 100 字节业务上限由 Service 校验。
	Bio string `gorm:"type:varchar(100) CHARACTER SET utf8mb4;not null;default:''"`
}
