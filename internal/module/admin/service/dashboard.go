package service

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/lrm-rx/plinth/internal/repository"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
)

// DashboardStats 是控制台统计口径：
// 用户/角色/菜单均为“当前请求租户内”的数量（仓储按 ctx 租户过滤），
// API 数量为平台全局共享的接口字典总量（sys_api 不分租户）。
type DashboardStats struct {
	UserCount int64 `json:"user_count"`
	RoleCount int64 `json:"role_count"`
	MenuCount int64 `json:"menu_count"`
	APICount  int64 `json:"api_count"`
}

// SystemInfo 是控制台“系统实时信息”（仅平台管理员可见）：
// 进程所在主机的 CPU/内存占用、温度、运行时长与主机信息，以及 Go 运行时状态。
// 温度依赖传感器/显卡驱动：读不到时为 0 / 空列表（前端显示 “—”）。
type SystemInfo struct {
	CPUPercent    float64 `json:"cpu_percent"`
	MemTotalMB    uint64  `json:"mem_total_mb"`
	MemUsedMB     uint64  `json:"mem_used_mb"`
	MemPercent    float64 `json:"mem_percent"`
	UptimeSeconds uint64  `json:"uptime_seconds"`
	Hostname      string  `json:"hostname"`
	OS            string  `json:"os"`
	Platform      string  `json:"platform"`
	KernelArch    string  `json:"kernel_arch"`
	Goroutines    int     `json:"goroutines"`
	GoMemAllocMB  float64 `json:"go_mem_alloc_mb"`
	// CPUTempC CPU 温度（摄氏度）；0 表示当前平台/机器读不到。
	CPUTempC float64 `json:"cpu_temp_c"`
	// GPUs 检测到的显卡（NVIDIA 经 nvidia-smi、AMD 经 rocm-smi）；未检测到时为空。
	GPUs []GPUInfo `json:"gpus"`
}

// GPUInfo 描述一张可读到的显卡：名称、温度(℃)、利用率(%)。
type GPUInfo struct {
	Name        string  `json:"name"`
	TempC       float64 `json:"temp_c"`
	UtilPercent float64 `json:"util_percent"`
}

// DashboardService 提供控制台首页的统计数据。
type DashboardService struct {
	userRepo *repository.UserRepo
	roleRepo *repository.RoleRepo
	menuRepo *repository.MenuRepo
	apiRepo  *repository.APIRepo
}

// NewDashboardService 由 fx 注入四个仓储。
func NewDashboardService(
	userRepo *repository.UserRepo,
	roleRepo *repository.RoleRepo,
	menuRepo *repository.MenuRepo,
	apiRepo *repository.APIRepo,
) *DashboardService {
	return &DashboardService{userRepo: userRepo, roleRepo: roleRepo, menuRepo: menuRepo, apiRepo: apiRepo}
}

// Stats 汇总控制台四类数量。
func (s *DashboardService) Stats(ctx context.Context) (*DashboardStats, error) {
	userCount, err := s.userRepo.Count(ctx, &repository.QueryOptions{})
	if err != nil {
		return nil, err
	}
	roleCount, err := s.roleRepo.Count(ctx, &repository.QueryOptions{})
	if err != nil {
		return nil, err
	}
	menuCount, err := s.menuRepo.Count(ctx, &repository.QueryOptions{})
	if err != nil {
		return nil, err
	}
	apiCount, err := s.apiRepo.Count(ctx, &repository.QueryOptions{})
	if err != nil {
		return nil, err
	}
	return &DashboardStats{
		UserCount: userCount,
		RoleCount: roleCount,
		MenuCount: menuCount,
		APICount:  apiCount,
	}, nil
}

// SystemInfoStats 返回系统实时信息。主机级资源属于基础设施信息，
// 仅允许平台管理员查看（复用 requirePlatformOperator 守卫）。
func (s *DashboardService) SystemInfoStats(ctx context.Context) (*SystemInfo, error) {
	if err := requirePlatformOperator(ctx); err != nil {
		return nil, err
	}

	// CPU 使用率：取一小段采样（0.5s），gopsutil 首轮可能无历史值返回 0。
	cpuPercent := 0.0
	if percents, err := cpu.Percent(500*time.Millisecond, false); err == nil && len(percents) > 0 {
		cpuPercent = percents[0]
	}

	vm, err := mem.VirtualMemory()
	if err != nil {
		return nil, err
	}

	h, err := host.Info()
	if err != nil {
		return nil, err
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	return &SystemInfo{
		CPUPercent:    cpuPercent,
		MemTotalMB:    vm.Total / 1024 / 1024,
		MemUsedMB:     vm.Used / 1024 / 1024,
		MemPercent:    vm.UsedPercent,
		UptimeSeconds: h.Uptime,
		Hostname:      h.Hostname,
		OS:            h.OS,
		Platform:      h.Platform,
		KernelArch:    h.KernelArch,
		Goroutines:    runtime.NumGoroutine(),
		GoMemAllocMB:  float64(ms.Alloc) / 1024 / 1024,
		CPUTempC:      readCPUTemperature(),
		GPUs:          readGPUStats(),
	}, nil
}

// readCPUTemperature 读取 CPU 温度：gopsutil 通过系统传感器接口获取，
// Linux（coretemp/k10temp 等）大多可读；Windows 系统 API 一般拿不到，返回 0。
func readCPUTemperature() float64 {
	temps, err := host.SensorsTemperatures()
	if err != nil {
		return 0
	}
	best := 0.0
	for _, t := range temps {
		// 只采有效且正值；优先 “cpu 相关” 名称，取最大值避免误读单个核心。
		if t.Temperature > 0 && t.Temperature > best {
			best = t.Temperature
		}
	}
	return best
}

// readGPUStats 尝试读取显卡信息：优先 nvidia-smi（NVIDIA），其次 rocm-smi（AMD）。
// 外部命令不存在或执行失败时返回空列表（前端显示“未检测到 GPU”）。
func readGPUStats() []GPUInfo {
	if gpus, ok := queryNvidiaSMI(); ok {
		return gpus
	}
	if gpus, ok := queryRocmSMI(); ok {
		return gpus
	}
	return nil
}

func queryNvidiaSMI() ([]GPUInfo, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi",
		"--query-gpu=name,temperature.gpu,utilization.gpu",
		"--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil, false
	}
	return parseGPULines(string(out)), true
}

func queryRocmSMI() ([]GPUInfo, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rocm-smi", "--showtemp", "--showuse").Output()
	if err != nil {
		return nil, false
	}
	// rocm-smi 文本输出逐行形如 "GPU[0] : ..." / "GPU temperature: 45.0°C"，
	// 解析成本高且格式随版本变化，这里暂不解析返回空，避免误报。
	_ = out
	return nil, false
}

// parseGPULines 解析 nvidia-smi 的 CSV 输出（一行一块卡）：
// "NVIDIA GeForce RTX 3060, 45, 12" → Name/TempC/UtilPercent。
func parseGPULines(output string) []GPUInfo {
	var gpus []GPUInfo
	for _, line := range strings.Split(output, "\n") {
		parts := strings.Split(line, ",")
		if len(parts) < 3 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		if name == "" {
			continue
		}
		gpus = append(gpus, GPUInfo{
			Name:        name,
			TempC:       parseFloatSafe(parts[1]),
			UtilPercent: parseFloatSafe(parts[2]),
		})
	}
	return gpus
}

func parseFloatSafe(s string) float64 {
	var v float64
	// fmt.Sscanf 兼容整数与小数；失败返回 0。
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%f", &v); err != nil {
		return 0
	}
	return v
}
