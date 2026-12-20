package repository

import (
	"context"
	"errors"
	"time"

	"github.com/lrm-rx/plinth/internal/model"
	"gorm.io/gorm"
)

// UserRepo 负责 sys_user 表（用户账号）的数据访问。
type UserRepo struct {
	BaseRepo[model.SysUser]
}

func NewUserRepo() *UserRepo {
	return &UserRepo{BaseRepo[model.SysUser]{tenantScoped: true}}
}

// GetByID 覆盖 BaseRepo 的通用版本：查询用户的同时预加载 Roles 关联（用户拥有的角色）。
func (d *UserRepo) GetByID(ctx context.Context, id uint) (*model.SysUser, error) {
	return d.BaseRepo.GetByID(ctx, id, "Roles")
}

// GetByUsername 按用户名查询用户，并预加载其 Roles（登录认证时常用）。
// 用户名在租户内唯一，因此会自动带上 ctx 中的租户条件。
// 用户不存在时返回 gorm.ErrRecordNotFound。
func (d *UserRepo) GetByUsername(ctx context.Context, username string) (*model.SysUser, error) {
	var user model.SysUser
	if err := d.scopedDB(ctx).Preload("Roles").Where("username = ?", username).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// FindByUsername 跨全部租户按用户名查找候选用户（预加载 Roles），
// 供“未填写租户编码”的登录使用：唯一命中即可确定租户。
// 用户名列有普通索引 idx_user_username（非唯一），保证该查询走索引。
func (d *UserRepo) FindByUsername(ctx context.Context, username string) ([]model.SysUser, error) {
	var users []model.SysUser
	if err := dbFrom(ctx).Preload("Roles").Where("username = ?", username).Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}

// GetTokenVersion 返回用户当前的 token 版本号（token_version 列，模型注释：
// “会话版本，自增使旧 token 失效”），用于会话吊销判断。
func (d *UserRepo) GetTokenVersion(ctx context.Context, id uint) (int, error) {
	var user model.SysUser
	if err := d.scopedDB(ctx).Select("token_version").First(&user, id).Error; err != nil {
		return 0, err
	}
	return user.TokenVersion, nil
}

// RecordLoginFailure 原子记录一次登录失败：在同一条 UPDATE 里让失败计数 +1，
// 并在计数达到 maxFailures 时把 locked_until 设为 now+lockDuration。
// 用 SQL 表达式而不是「先读后写」，避免并发尝试互相覆盖计数、漏掉阈值。
// 返回更新后的连续失败次数。
func (d *UserRepo) RecordLoginFailure(ctx context.Context, id uint, maxFailures int, lockDuration time.Duration, now time.Time) (int, error) {
	lockedUntil := now.Add(lockDuration)
	if err := d.scopedDB(ctx).Model(&model.SysUser{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"login_fail_count": gorm.Expr("login_fail_count + 1"),
			"locked_until": gorm.Expr(
				"CASE WHEN login_fail_count + 1 >= ? THEN ? ELSE locked_until END",
				maxFailures, lockedUntil,
			),
		}).Error; err != nil {
		return 0, err
	}

	var user model.SysUser
	if err := d.scopedDB(ctx).Select("login_fail_count").First(&user, id).Error; err != nil {
		return 0, err
	}
	return user.LoginFailCount, nil
}

// ResetLoginFailure 清零连续失败次数并解除锁定（登录成功或锁定期内用正确密码登录时调用）。
func (d *UserRepo) ResetLoginFailure(ctx context.Context, id uint) error {
	return d.scopedDB(ctx).Model(&model.SysUser{}).Where("id = ?", id).
		Updates(map[string]interface{}{
			"login_fail_count": 0,
			"locked_until":     nil,
		}).Error
}

// IncrementTokenVersionForTenant 使某租户下全部用户的已签发令牌失效，
// 用于停用租户等生命周期变更。
func (d *UserRepo) IncrementTokenVersionForTenant(ctx context.Context, tenantID uint) error {
	return dbFrom(ctx).Model(&model.SysUser{}).
		Where("tenant_id = ?", tenantID).
		UpdateColumn("token_version", gorm.Expr("token_version + 1")).Error
}

// IncrementTokenVersionForRole 使拥有某角色的全部用户令牌失效，用于停用角色后
// 防止重新启用时旧会话自动恢复权限。
func (d *UserRepo) IncrementTokenVersionForRole(ctx context.Context, roleID uint) error {
	var userIDs []uint
	if err := dbFrom(ctx).Table("sys_user_role").Where("sys_role_id = ?", roleID).Pluck("sys_user_id", &userIDs).Error; err != nil {
		return err
	}
	if len(userIDs) == 0 {
		return nil
	}
	return dbFrom(ctx).Model(&model.SysUser{}).
		Where("id IN ?", userIDs).
		UpdateColumn("token_version", gorm.Expr("token_version + 1")).Error
}

// Update 只更新用户的基础字段；Roles 关联统一由 SetRoles 维护。
// 注意：Update 会把传入的字段值原样写入数据库，不做任何加工——若需要修改
// Password 列，请务必传入哈希后的密文，绝不能传明文。
func (d *UserRepo) Update(ctx context.Context, user *model.SysUser) error {
	return d.BaseRepo.Update(ctx, user, "Nickname", "Email", "Phone", "Avatar", "Status", "Password", "TokenVersion")
}

// Delete 软删除用户并清除其角色关联（sys_user_role 中间表）。因为该行并未
// 物理删除，username 列的唯一索引依然被占用，所以这里先把 username 改写为带
// 前缀的唯一字符串以释放索引，之后相同的用户名才能被新账号重新使用；被软删除
// 的行保留在表中以便审计。整个过程放在同一个事务（Transaction）中执行，任一步
// 失败都会自动回滚。
func (d *UserRepo) Delete(ctx context.Context, id uint) error {
	return Transaction(ctx, func(ctx context.Context) error {
		if err := d.scopedDB(ctx).Model(&model.SysUser{}).Where("id = ?", id).
			Update("username", gorm.Expr("CONCAT('del#', id, '#', LEFT(username, 40))")).Error; err != nil {
			return err
		}
		return d.scopedDB(ctx).Select("Roles").Delete(&model.SysUser{ID: id}).Error
	})
}

// SetRoles 用 roleIDs 整体替换用户的角色关联（先清空旧的绑定记录，再写入新的）。
// 会先校验用户与待绑定的角色都属于当前租户，防止通过主键猜号把其他租户的
// 角色绑给本租户用户（造成越权）。
func (d *UserRepo) SetRoles(ctx context.Context, userID uint, roleIDs []uint) error {
	var user model.SysUser
	if err := d.scopedDB(ctx).First(&user, userID).Error; err != nil {
		return err
	}
	var roles []model.SysRole
	if len(roleIDs) > 0 {
		if err := d.scopedDB(ctx).Model(&model.SysRole{}).Where("id IN ?", roleIDs).Find(&roles).Error; err != nil {
			return err
		}
		if len(roles) != len(roleIDs) {
			return errors.New("包含不属于当前租户的角色")
		}
	}
	return dbFrom(ctx).Model(&user).Association("Roles").Replace(roles)
}
