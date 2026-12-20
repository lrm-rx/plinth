<template>
  <div>
    <el-row :gutter="20" style="margin-bottom: 20px">
      <el-col :span="6">
        <el-card shadow="hover">
          <template #header>用户总数</template>
          <div class="stat-value">{{ stats ? stats.user_count : '--' }}</div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <template #header>角色数量</template>
          <div class="stat-value">{{ stats ? stats.role_count : '--' }}</div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <template #header>菜单数量</template>
          <div class="stat-value">{{ stats ? stats.menu_count : '--' }}</div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card shadow="hover">
          <template #header>API 数量</template>
          <div class="stat-value">{{ stats ? stats.api_count : '--' }}</div>
        </el-card>
      </el-col>
    </el-row>

    <!-- 系统实时信息：仅平台管理员可见，后端 SSE 推送（一条长连接，断开自动重连） -->
    <el-card v-if="isPlatform" shadow="hover" style="margin-bottom: 20px">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>系统实时信息</span>
          <span style="font-size: 12px; color: #909399">实时推送 {{ connected ? '已连接' : '重连中…' }}</span>
        </div>
      </template>
      <div v-if="sys" class="sys-grid">
        <div class="sys-ring-row">
          <div class="sys-ring">
            <el-progress type="circle" :width="120" :stroke-width="10" :percentage="round(sys.cpu_percent)" :color="pctColor(sys.cpu_percent)">
              <template #default>
                <div class="ring-title">CPU</div>
                <div class="ring-value">{{ round(sys.cpu_percent) }}%</div>
                <div v-if="sys.cpu_temp_c > 0" class="ring-sub">{{ sys.cpu_temp_c.toFixed(0) }} ℃</div>
                <div v-else class="ring-sub">温度 —</div>
              </template>
            </el-progress>
          </div>
          <div class="sys-ring">
            <el-progress type="circle" :width="120" :stroke-width="10" :percentage="round(sys.mem_percent)" :color="pctColor(sys.mem_percent)">
              <template #default>
                <div class="ring-title">内存</div>
                <div class="ring-value">{{ round(sys.mem_percent) }}%</div>
                <div class="ring-sub">{{ fmtGB(sys.mem_used_mb) }} / {{ fmtGB(sys.mem_total_mb) }} GB</div>
              </template>
            </el-progress>
          </div>
          <!-- GPU 温度环（最热显卡）：有可读 GPU 才显示 -->
          <div v-if="hotGpu" class="sys-ring">
            <el-progress type="circle" :width="120" :stroke-width="10" :percentage="round(hotGpu.temp_c)" :color="pctColor(hotGpu.temp_c)">
              <template #default>
                <div class="ring-title">GPU（最热）</div>
                <div class="ring-value">{{ hotGpu.temp_c.toFixed(0) }} ℃</div>
                <div class="ring-sub">利用率 {{ hotGpu.util_percent.toFixed(0) }}%</div>
              </template>
            </el-progress>
          </div>
        </div>
        <!-- 固定 4 列表格：每行 = 标签|值|标签|值，左右分布，列宽固定 -->
        <div v-if="pairRows.length" class="info-table">
          <template v-for="(pair, idx) in pairRows" :key="idx">
            <div class="cell cell-label">{{ pair[0].label }}</div>
            <div class="cell cell-value">{{ pair[0].value }}</div>
            <div class="cell cell-label">{{ pair[1].label }}</div>
            <div class="cell cell-value">{{ pair[1].value }}</div>
          </template>
        </div>
      </div>
      <div v-else class="stat-value">连接服务中…</div>
    </el-card>

    <el-card>
      <template #header>欢迎使用 Plinth Admin</template>
      <p>这是一个基于 <strong>Go (Gin + GORM + Casbin)</strong> 和 <strong>Vue 3 (Element Plus)</strong> 构建的后台管理框架。</p>
      <p>主要功能包括：</p>
      <ul>
        <li>JWT 鉴权</li>
        <li>基于 Casbin 的 RBAC 权限管理</li>
        <li>用户 / 角色 / 菜单 管理</li>
        <li>多租户数据隔离与平台功能分配</li>
      </ul>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { getDashboardStats, getSystemInfo, type DashboardStats, type SystemInfo } from '@/api/dashboard'

const stats = ref<DashboardStats | null>(null)
const sys = ref<SystemInfo | null>(null)
const connected = ref(false)

// hotGpu 取温度最高的显卡，供 GPU 环形进度条使用。
const hotGpu = computed<SystemInfo['gpus'][number] | null>(() => {
  const gpus = sys.value?.gpus
  if (!gpus || gpus.length === 0) return null
  return gpus.reduce((a, b) => (b.temp_c > a.temp_c ? b : a))
})

// infoRows 系统信息条目（标签+值，按固定顺序）。
const infoRows = computed<{ label: string; value: string }[]>(() => {
  const s = sys.value
  if (!s) return []
  const gpuLines = (s.gpus || []).map((g) => `${g.name}：${g.temp_c.toFixed(0)} ℃ / 利用率 ${g.util_percent.toFixed(0)}%`)
  return [
    { label: '主机名', value: s.hostname },
    { label: '系统', value: `${s.os}（${s.platform} / ${s.kernel_arch}）` },
    { label: 'CPU 温度', value: s.cpu_temp_c > 0 ? `${s.cpu_temp_c.toFixed(1)} ℃` : '—（当前平台/机器无传感器）' },
    { label: '已运行', value: fmtUptime(s.uptime_seconds) },
    { label: 'GPU 信息', value: gpuLines.length ? gpuLines.join('\n') : '未检测到可读的独立 GPU（NVIDIA/AMD）' },
    { label: 'Goroutine 数', value: String(s.goroutines) },
    { label: '进程内存 (Go Heap)', value: `${s.go_mem_alloc_mb.toFixed(1)} MB` },
    { label: '内存总量', value: `${fmtGB(s.mem_total_mb)} GB` },
  ]
})

// pairRows 把条目两两分组，每行渲染两个指标（标签|值|标签|值，即 4 列）。
const pairRows = computed<{ label: string; value: string }[][]>(() => {
  const items = infoRows.value
  const pairs: { label: string; value: string }[][] = []
  for (let i = 0; i < items.length; i += 2) {
    const second = items[i + 1] ?? { label: '', value: '—' }
    pairs.push([items[i], second])
  }
  return pairs
})

// 系统实时信息仅平台管理员可见（登录后 localStorage 存有 tenant_code=platform）。
const tenantCode = localStorage.getItem('tenant_code')
const isPlatform = !tenantCode || tenantCode === 'platform'

let mounted = false
let sysAbort: AbortController | null = null
let reconnectTimer: ReturnType<typeof setTimeout> | undefined

async function loadStats() {
  try {
    const res: any = await getDashboardStats()
    stats.value = res.data
  } catch {
    // 统计加载失败保持 "--" 占位，不阻塞页面
  }
}

// loadSystemOnce 先拉取一次系统信息快照：保证页面立即有数据渲染（表格/环形图），
// 即使 SSE 因代理缓冲等暂不可用也不至于空白。
async function loadSystemOnce() {
  if (!isPlatform) return
  try {
    const res: any = await getSystemInfo()
    if (res?.data) sys.value = res.data
  } catch {
    // 忽略：SSE 连接会持续重试，或等待后端就绪
  }
}

// startSystemStream 建立一条 SSE 长连接实时接收系统指标；
// 由于浏览器的 EventSource 无法携带 Authorization 头，这里用 fetch 流式读取
// （同样是单条长连接、非轮询），断线后 3 秒自动重连。
function startSystemStream() {
  if (!isPlatform || !mounted) return
  const controller = new AbortController()
  sysAbort = controller
  const base = import.meta.env.VITE_API_BASE || ''
  const token = localStorage.getItem('token') || ''

  ;(async () => {
    try {
      const res = await fetch(`${base}/admin/dashboard/system/stream`, {
        headers: { Authorization: `Bearer ${token}` },
        signal: controller.signal,
      })
      if (!res.ok || !res.body) {
        throw new Error(`sse http ${res.status}`)
      }
      connected.value = true
      const reader = res.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        let idx = buffer.indexOf('\n\n')
        while (idx >= 0) {
          const frame = buffer.slice(0, idx)
          buffer = buffer.slice(idx + 2)
          const dataLine = frame.split('\n').find((l) => l.startsWith('data: '))
          if (dataLine) {
            try {
              sys.value = JSON.parse(dataLine.slice(6))
            } catch {
              /* ignore malformed frame */
            }
          }
          idx = buffer.indexOf('\n\n')
        }
      }
    } catch {
      /* 连接中断，走重连 */
    } finally {
      connected.value = false
      sysAbort = null
      if (mounted) {
        reconnectTimer = setTimeout(startSystemStream, 3000)
      }
    }
  })()
}

function stopSystemStream() {
  mounted = false
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = undefined
  }
  if (sysAbort) {
    sysAbort.abort()
    sysAbort = null
  }
  connected.value = false
}

function fmtGB(mb: number): string {
  return (mb / 1024).toFixed(1)
}

// round 把百分比取整并夹在 0-100，供环形进度条使用。
function round(v: number): number {
  if (Number.isNaN(v)) return 0
  return Math.min(100, Math.max(0, Math.round(v)))
}

// pctColor 按使用率给进度条配色：<70 蓝、<85 橙、>=85 红。
function pctColor(v: number): string {
  if (v >= 85) return '#f56c6c'
  if (v >= 70) return '#e6a23c'
  return '#409eff'
}

function fmtUptime(seconds: number): string {
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  if (days > 0) return `${days} 天 ${hours} 小时 ${minutes} 分`
  if (hours > 0) return `${hours} 小时 ${minutes} 分`
  return `${minutes} 分`
}

onMounted(() => {
  mounted = true
  loadStats()
  if (isPlatform) {
    loadSystemOnce()
    startSystemStream()
  }
})

onBeforeUnmount(stopSystemStream)
</script>

<style scoped>
.stat-value {
  font-size: 32px;
  font-weight: bold;
  color: #409eff;
  text-align: center;
}
.sys-grid {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.sys-ring-row {
  display: flex;
  gap: 40px;
  flex-wrap: wrap;
}
.sys-ring {
  text-align: center;
}
.ring-title {
  font-size: 12px;
  color: #909399;
}
.ring-value {
  font-size: 20px;
  font-weight: bold;
  color: #303133;
}
.ring-sub {
  font-size: 11px;
  color: #909399;
  margin-top: 2px;
}
.info-table {
  display: grid;
  grid-template-columns: 130px minmax(0, 1fr) 130px minmax(0, 1fr);
  margin-top: 12px;
  border: 1px solid #ebeef5;
  border-radius: 4px;
  overflow: hidden;
}
.cell {
  padding: 8px 12px;
  font-size: 13px;
  min-width: 0;
}
.cell-label {
  background: #f5f7fa;
  color: #606266;
  font-size: 12px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cell-value {
  color: #303133;
  white-space: pre-line;
  word-break: break-word;
}
.info-table > .cell:not(:nth-child(4n)) {
  border-right: 1px solid #ebeef5;
}
.info-table > .cell:not(:nth-last-child(-n + 4)) {
  border-bottom: 1px solid #ebeef5;
}
</style>
