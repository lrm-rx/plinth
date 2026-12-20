import request from '@/utils/request'

export interface LoginPayload {
  username: string
  password: string
  tenant_code?: string
  captcha_id?: string
  captcha_code?: string
}

export interface CaptchaData {
  enabled: boolean
  captcha_id?: string
  image?: string
}

export interface AuthSession {
  token: string
  refresh_token?: string
  expires_at?: number
  refresh_expires_at?: number
  tenant_id?: number
  tenant_code?: string
  user_id?: number
  username?: string
  nickname?: string
}

export function login(data: LoginPayload) {
  return request.post('/admin/login', data)
}

// 获取登录图形验证码；服务端关闭验证码时返回 { enabled: false }。
export function getCaptcha() {
  return request.get('/admin/captcha')
}

// 登出时把 refresh token 放在 X-Refresh-Token 头里，后端会同时拉黑 access 与 refresh。
export function logout(refreshToken?: string) {
  return request.post('/admin/logout', null, {
    headers: refreshToken ? { 'X-Refresh-Token': refreshToken } : undefined,
  })
}

export function getProfile() {
  return request.get('/admin/profile')
}

export function getUserMenuTree() {
  return request.get('/admin/menus/user')
}

export function getUserPermissions() {
  return request.get('/admin/permissions')
}
