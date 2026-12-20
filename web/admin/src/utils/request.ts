import axios, { type InternalAxiosRequestConfig } from 'axios'
import { ElMessage } from 'element-plus'
import router from '@/router'
import { useUserStore } from '@/store/user'
import { CODE_TENANT_SELECT_REQUIRED } from '@/constants'

const baseURL = import.meta.env.VITE_API_BASE || ''

const request = axios.create({
  baseURL,
  timeout: 10000,
})

request.interceptors.request.use(
  (config) => {
    const token = localStorage.getItem('token')
    if (token) {
      config.headers.Authorization = `Bearer ${token}`
    }
    // 多租户：登录后把租户编码带给后端。鉴权接口从 JWT 取租户，
    // 公开接口（如 /api/configs/public、上传）据此识别租户。
    const tenantCode = localStorage.getItem('tenant_code')
    if (tenantCode) {
      config.headers['X-Tenant-Code'] = tenantCode
    }
    return config
  },
  (error) => Promise.reject(error)
)

// 401：清空登录态（含 Pinia store）并跳回登录页。
// 直接 clearAuth 而不调用 logout 接口，避免登出请求再次 401 造成递归。
function handleUnauthorized() {
  useUserStore().clearAuth()
  if (router.currentRoute.value.name !== 'Login') {
    router.replace('/login')
  }
}

// 无感刷新：access token 过期时，用 refresh token 换一对新令牌并重放原请求。
// 单飞：并发的多个 401 只发一次刷新请求，其余等待同一个 Promise。
let refreshing: Promise<string | null> | null = null

async function refreshAccessToken(): Promise<string | null> {
  const refresh = localStorage.getItem('refresh_token')
  if (!refresh) return null
  try {
    // 用裸 axios 而不是 request 实例：避免刷新请求本身返回 401 时再次进入拦截器造成递归。
    const { data } = await axios.post(`${baseURL}/admin/refresh`, { refresh_token: refresh }, { timeout: 10000 })
    if (data?.code === 0 && data?.data?.token) {
      useUserStore().applySession(data.data)
      return data.data.token
    }
  } catch {
    // 刷新失败（refresh token 过期/被拉黑/用户被禁用）：交给外层清空登录态
  }
  return null
}

function getRefreshing(): Promise<string | null> {
  if (!refreshing) {
    refreshing = refreshAccessToken().finally(() => {
      refreshing = null
    })
  }
  return refreshing
}

request.interceptors.response.use(
  (response) => {
    const res = response.data
    if (res.code !== 0) {
      // 把业务码与附加数据（如候选租户列表）挂在错误对象上，供页面细粒度处理。
      const err: any = new Error(res.message || '请求失败')
      err.code = res.code
      err.data = res.data ?? null
      // 多租户同名登录：不弹通用错误提示，由登录页展示“选择租户”对话框。
      if (res.code === CODE_TENANT_SELECT_REQUIRED) {
        return Promise.reject(err)
      }
      ElMessage.error(err.message)
      if (res.code === 401) {
        handleUnauthorized()
      }
      return Promise.reject(err)
    }
    return res
  },
  async (error) => {
    const config = error.config as (InternalAxiosRequestConfig & { _retry?: boolean }) | undefined
    const status = error.response?.status
    const url = String(config?.url || '')

    if (status === 401 && config && !config._retry && !url.includes('/admin/refresh') && !url.includes('/admin/login')) {
      config._retry = true
      const newToken = await getRefreshing()
      if (newToken) {
        const headers = config.headers as any
        if (typeof headers?.set === 'function') {
          headers.set('Authorization', `Bearer ${newToken}`)
        } else {
          config.headers = config.headers ?? ({} as any)
          ;(config.headers as any).Authorization = `Bearer ${newToken}`
        }
        return request(config)
      }
    }

    if (status === 401) {
      handleUnauthorized()
    }
    ElMessage.error(error.response?.data?.message || error.message || '网络错误')
    return Promise.reject(error)
  }
)

export default request
