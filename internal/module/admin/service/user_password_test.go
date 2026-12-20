package service

import (
	"context"
	"testing"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

// TestUserServicePasswordPolicy 验证创建用户与修改密码时都会执行密码强度校验。
func TestUserServicePasswordPolicy(t *testing.T) {
	setupAuthTestEnvironment(t)
	svc := NewUserService(repository.NewUserRepo())
	ctx := context.Background()

	for _, pw := range []string{"12345678", "abcdefgh", "short1!"} {
		if err := svc.Create(ctx, &CreateUserRequest{Username: "weak-" + pw, Password: pw}); err == nil {
			t.Errorf("Create accepted weak password %q", pw)
		}
	}

	if err := svc.Create(ctx, &CreateUserRequest{Username: "strong-user", Password: "Str0ng!Pass"}); err != nil {
		t.Fatalf("Create rejected strong password: %v", err)
	}
	var user model.SysUser
	if err := app.DB.Where("username = ?", "strong-user").First(&user).Error; err != nil {
		t.Fatalf("load created user: %v", err)
	}

	// 更新为弱密码必须被拒绝，且原密码/令牌版本不被改动。
	if err := svc.Update(ctx, user.ID, &UpdateUserRequest{Password: "12345678"}); err == nil {
		t.Fatal("Update accepted weak password")
	}
	after := reloadAuthTestUser(t, user.ID)
	if after.TokenVersion != user.TokenVersion {
		t.Fatal("rejected password update must not bump token_version")
	}

	// 更新为强密码：成功，且 token_version 递增（旧会话失效）。
	if err := svc.Update(ctx, user.ID, &UpdateUserRequest{Password: "An0ther!Pass"}); err != nil {
		t.Fatalf("Update rejected strong password: %v", err)
	}
	after = reloadAuthTestUser(t, user.ID)
	if after.TokenVersion == user.TokenVersion {
		t.Fatal("successful password update should bump token_version")
	}
}
