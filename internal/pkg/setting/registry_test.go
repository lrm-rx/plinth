package setting

import "testing"

// TestResourceDomainDefinition 校验内置注册表包含 ResourceDomainKey 项：
// 默认值应为空（留空表示沿用当前请求域名），且须对公网公开。
func TestResourceDomainDefinition(t *testing.T) {
	for _, item := range registry {
		if item.Key != ResourceDomainKey {
			continue
		}
		if item.Value != "" {
			t.Fatalf("default value = %q, want empty", item.Value)
		}
		if !item.IsPublic {
			t.Fatal("resource domain must be public")
		}
		return
	}
	t.Fatalf("%s is not registered", ResourceDomainKey)
}
