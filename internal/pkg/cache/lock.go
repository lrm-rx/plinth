package cache

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"time"
)

// ── 分布式锁（基于 Redis SET NX EX + 原子 CAS 释放）──
//
// 全局 Casbin Enforcer（内存策略 + 数据库策略）在多实例部署时是跨进程共享资源：
// 两个实例同时对角色改授权会交错 Remove/Add/Save。process 内的互斥（如
// RoleService.policyMu）解决不了跨实例竞争，因此这里提供跨实例的分布式互斥锁，
// 供所有修改 Casbin 策略的入口在进入临界区前获取。

var (
	// ErrLockTimeout 表示在 lockWaitMax 时间内未能获取分布式锁。
	ErrLockTimeout = errors.New("获取分布式锁超时，请稍后重试")
)

const (
	// policyLockKey 是 Casbin 策略写入的全局锁 key（逻辑 key，存储层会补前缀）。
	policyLockKey = "lock:casbin:policy"
	// policyLockTTL 是锁的自动过期时间：远大于单次策略重建耗时，
	// 即使持有者异常退出也不会死锁。
	policyLockTTL = 30 * time.Second
	// lockWaitMax 是等待获取锁的最长时间；超过则返回 ErrLockTimeout。
	lockWaitMax = 30 * time.Second
	// lockRetryInterval 是获取失败后的重试间隔。
	lockRetryInterval = 50 * time.Millisecond
)

var lockSeq atomic.Uint64

// WithPolicyLock 在跨实例/进程上互斥执行 fn（本进程内的互斥由调用方自带的
// policyMu 负责；这里再加一层 Redis 锁，保证多实例部署时策略写入串行化）。
//
// 锁释放采用「持有者 token + 原子 CAS 删除」：即使本进程在持有期间暂停导致
// 锁被 TTL 过期、被其它实例重新获取，本进程释放时也不会误删别人的锁。
//
// 注意：Redis 不可用（store 为 nil）时退化为直接执行 fn——此时进程内 policyMu
// 仍能保证单实例正确；生产环境务必确保 Redis 可用。
func WithPolicyLock(fn func() error) error {
	if store == nil {
		return fn()
	}
	token := fmt.Sprintf("%d-%d", os.Getpid(), lockSeq.Add(1))
	deadline := time.Now().Add(lockWaitMax)
	for {
		ok, err := store.SetNX(policyLockKey, token, policyLockTTL)
		if err != nil {
			return fmt.Errorf("获取分布式锁失败: %w", err)
		}
		if ok {
			defer func() {
				_, _ = store.DelIfEquals(policyLockKey, token)
			}()
			return fn()
		}
		if time.Now().After(deadline) {
			return ErrLockTimeout
		}
		time.Sleep(lockRetryInterval)
	}
}
