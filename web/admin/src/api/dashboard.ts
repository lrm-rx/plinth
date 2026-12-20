import request from '@/utils/request'

export interface DashboardStats {
  user_count: number
  role_count: number
  menu_count: number
  api_count: number
}

// 控制台统计：用户/角色/菜单为当前租户维度，API 为平台全局接口字典数量。
export function getDashboardStats() {
  return request.get('/admin/dashboard/stats')
}

export interface SystemInfo {
  cpu_percent: number
  mem_total_mb: number
  mem_used_mb: number
  mem_percent: number
  uptime_seconds: number
  hostname: string
  os: string
  platform: string
  kernel_arch: string
  goroutines: number
  go_mem_alloc_mb: number
  cpu_temp_c: number
  gpus: { name: string; temp_c: number; util_percent: number }[]
}

// 系统实时信息（一次性快照），通常只在 SSE 不可用时作为兜底。
export function getSystemInfo() {
  return request.get('/admin/dashboard/system')
}
