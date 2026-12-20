import request from '@/utils/request'

export interface TenantItem {
  id: number
  code: string
  name: string
  status: number
  remark: string
  created_at?: string
}

export function getTenantList(params: { page: number; page_size: number }) {
  return request.get('/admin/tenants', { params })
}

export function getTenantById(id: number) {
  return request.get(`/admin/tenants/${id}`)
}

export function createTenant(data: { code: string; name: string; remark?: string }) {
  return request.post('/admin/tenants', data)
}

export function updateTenant(
  id: number,
  data: { code?: string; name?: string; remark?: string; status?: number }
) {
  return request.put(`/admin/tenants/${id}`, data)
}

export function deleteTenant(id: number) {
  return request.delete(`/admin/tenants/${id}`)
}

export interface PublicTenant {
  id: number
  code: string
  name: string
}

// 公开接口：返回所有启用中的租户（含平台租户），供登录页“租户选择”下拉使用。
export function getPublicTenants() {
  return request.get('/api/tenants')
}

// 平台功能分配：返回可分配的平台模板菜单树与该租户当前已分配集合
export function getTenantMenus(id: number) {
  return request.get(`/admin/tenants/${id}/menus`)
}

// 平台功能分配：保存该租户的菜单/模块白名单（模板菜单 id 集合）
export function assignTenantMenus(id: number, menuIds: number[]) {
  return request.put(`/admin/tenants/${id}/menus`, { menu_ids: menuIds })
}
