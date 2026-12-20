import { defineStore } from 'pinia'
import { ref } from 'vue'
import { login as loginApi, logout as logoutApi, getProfile, getUserMenuTree, getUserPermissions, type AuthSession, type LoginPayload } from '@/api/auth'

export interface UserInfo {
  id: number
  username: string
  nickname: string
  avatar: string
  email: string
  phone: string
}

export interface MenuNode {
  id: number
  name: string
  path: string
  component: string
  icon: string
  permission: string
  children?: MenuNode[]
}

export const useUserStore = defineStore('user', () => {
  const token = ref(localStorage.getItem('token') || '')
  // refresh token 只用于 /admin/refresh 换发新令牌，不随业务请求发送。
  const refreshToken = ref(localStorage.getItem('refresh_token') || '')
  // 多租户：登录响应会带 tenant_id / tenant_code，登录后整站请求都落在该租户内。
  const tenantCode = ref(localStorage.getItem('tenant_code') || '')
  const userInfo = ref<UserInfo | null>(null)
  const menuTree = ref<MenuNode[]>([])
  const permissions = ref<string[]>([])

  async function login(payload: LoginPayload) {
    const res: any = await loginApi(payload)
    applySession(res.data)
    // 记录租户：租户编码来自登录请求（留空时后端默认平台租户），响应回填正式编码。
    tenantCode.value = res.data.tenant_code || payload.tenant_code || ''
    if (tenantCode.value) {
      localStorage.setItem('tenant_code', tenantCode.value)
    }
    return res.data
  }

  // applySession 写入登录 / 刷新接口返回的令牌对（刷新接口也会返回新的 refresh_token）。
  function applySession(data: AuthSession) {
    if (data.token) {
      token.value = data.token
      localStorage.setItem('token', data.token)
    }
    if (data.refresh_token) {
      refreshToken.value = data.refresh_token
      localStorage.setItem('refresh_token', data.refresh_token)
    }
  }

  async function fetchProfile() {
    const res: any = await getProfile()
    userInfo.value = res.data
    return res.data
  }

  async function fetchMenus() {
    const res: any = await getUserMenuTree()
    menuTree.value = res.data || []
    return menuTree.value
  }

  async function fetchPermissions() {
    const res: any = await getUserPermissions()
    permissions.value = res.data || []
    return permissions.value
  }

  function hasPermission(perm: string): boolean {
    if (permissions.value.includes('*')) return true
    return permissions.value.includes(perm)
  }

  // clearAuth 只清前端登录态（不调登出接口），供 401 拦截器复用，避免递归。
  function clearAuth() {
    token.value = ''
    refreshToken.value = ''
    tenantCode.value = ''
    userInfo.value = null
    menuTree.value = []
    permissions.value = []
    localStorage.removeItem('token')
    localStorage.removeItem('refresh_token')
    localStorage.removeItem('tenant_code')
  }

  async function logout() {
    try {
      if (token.value) await logoutApi(refreshToken.value || undefined)
    } catch { /* ignore */ }
    clearAuth()
  }

  return { token, refreshToken, tenantCode, userInfo, menuTree, permissions, login, applySession, fetchProfile, fetchMenus, fetchPermissions, hasPermission, clearAuth, logout }
})
