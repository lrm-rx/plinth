<template>
  <div>
    <el-card>
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>租户管理</span>
          <el-button v-if="userStore.hasPermission('system:tenant:add')" type="primary" @click="openDialog()">新增租户</el-button>
        </div>
      </template>

      <!-- 创建租户会自动生成租户管理员账号，这里给出提示，避免误操作。 -->
      <el-alert
        type="info"
        :closable="false"
        show-icon
        title="新建租户后将自动复制平台菜单模板、创建租户超管（admin/admin123）并隔离该租户数据；租户登录请填写 tenant_code。"
        style="margin-bottom: 16px"
      />

      <el-table :data="tableData" v-loading="loading" stripe>
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column prop="code" label="租户编码" width="160" />
        <el-table-column prop="name" label="租户名称" min-width="160" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.status === 1 ? 'success' : 'danger'">{{ row.status === 1 ? '正常' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="备注" min-width="160" show-overflow-tooltip />
        <el-table-column prop="created_at" label="创建时间" width="170" />
        <el-table-column v-if="userStore.hasPermission('system:tenant:edit') || userStore.hasPermission('system:tenant:delete')" label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <el-button v-if="row.id !== 0 && userStore.hasPermission('system:tenant:edit')" link type="warning" @click="openAssign(row)">功能分配</el-button>
            <el-button v-if="userStore.hasPermission('system:tenant:edit')" link type="primary" @click="openDialog(row)">编辑</el-button>
            <el-popconfirm v-if="userStore.hasPermission('system:tenant:delete')" title="确认删除该租户及其隔离数据？" @confirm="handleDelete(row.id)">
              <template #reference>
                <el-button link type="danger">删除</el-button>
              </template>
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
      <div style="margin-top: 16px; display: flex; justify-content: flex-end">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50]"
          layout="total, sizes, prev, pager, next"
          @size-change="fetchData"
          @current-change="fetchData"
        />
      </div>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="form.id ? '编辑租户' : '新增租户'" width="480px" destroy-on-close>
      <el-form ref="formRef" :model="form" :rules="rules" label-width="90px">
        <el-form-item label="租户编码" prop="code">
          <el-input
            v-model="form.code"
            placeholder="2-32 位小写字母/数字/下划线/连字符（可修改）"
            @input="form.code = form.code.toLowerCase()"
          />
        </el-form-item>
        <el-form-item label="租户名称" prop="name">
          <el-input v-model="form.name" placeholder="如：示例公司" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.remark" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item v-if="form.id" label="状态">
          <el-radio-group v-model="form.status">
            <el-radio :value="1">正常</el-radio>
            <el-radio :value="0">停用</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitLoading" @click="handleSubmit">确定</el-button>
      </template>
    </el-dialog>

    <!-- 平台给租户分配“菜单/模块”白名单（强制收敛该租户菜单库） -->
    <el-dialog v-model="assignVisible" :title="`功能分配：${assignTenant ? assignTenant.name : ''}（${assignTenant ? assignTenant.code : ''}）`" width="480px">
      <el-alert
        type="warning"
        :closable="false"
        show-icon
        title="保存后该租户菜单库将收敛到所勾选功能：范围外的菜单（含租户自定义）会被移除，租户内所有角色随之失去对应权限。"
        style="margin-bottom: 12px"
      />
      <el-alert
        v-if="!assignLoading && !assignLoaded"
        type="error"
        :closable="false"
        show-icon
        title="功能分配加载失败，请关闭后重试；为避免误清空权限，保存已禁用"
        style="margin-bottom: 12px"
      />
      <el-tree
        ref="menuTreeRef"
        :data="assignTree"
        show-checkbox
        node-key="id"
        default-expand-all
        :props="{ label: 'name', children: 'children' }"
        style="max-height: 420px; overflow: auto"
      />
      <template #footer>
        <el-button @click="assignVisible = false">取消</el-button>
        <el-button type="primary" :loading="assignLoading" :disabled="!assignLoaded" @click="handleAssignSave">保存分配</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted, nextTick } from 'vue'
import { ElMessage, type FormInstance } from 'element-plus'
import {
  getTenantList,
  createTenant,
  updateTenant,
  deleteTenant,
  getTenantMenus,
  assignTenantMenus,
} from '@/api/tenant'
import { useUserStore } from '@/store/user'

const userStore = useUserStore()

const loading = ref(false)
const submitLoading = ref(false)
const dialogVisible = ref(false)
const formRef = ref<FormInstance>()
const tableData = ref<any[]>([])
const page = ref(1)
const pageSize = ref(10)
const total = ref(0)

// 功能分配（平台给租户勾选菜单/模块白名单）
const assignVisible = ref(false)
const assignLoading = ref(false)
const assignLoaded = ref(false)
const assignTenant = ref<any>(null)
const assignTree = ref<any[]>([])
const menuTreeRef = ref<any>(null)

const defaultForm = { id: 0, code: '', name: '', remark: '', status: 1 }
const form = reactive({ ...defaultForm })

const rules = {
  code: [
    { required: true, message: '请输入租户编码', trigger: 'blur' },
    { pattern: /^[a-z0-9_-]{2,32}$/, message: '2-32 位小写字母/数字/下划线/连字符', trigger: 'blur' },
  ],
  name: [{ required: true, message: '请输入租户名称', trigger: 'blur' }],
}

async function fetchData() {
  loading.value = true
  try {
    const res: any = await getTenantList({ page: page.value, page_size: pageSize.value })
    tableData.value = res.data.list || []
    total.value = res.data.total || 0
  } finally {
    loading.value = false
  }
}

function openDialog(row?: any) {
  Object.assign(form, defaultForm)
  if (row) {
    Object.assign(form, {
      id: row.id,
      code: row.code,
      name: row.name,
      remark: row.remark,
      status: row.status,
    })
  }
  dialogVisible.value = true
}

async function handleSubmit() {
  await formRef.value?.validate()
  submitLoading.value = true
  try {
    if (form.id) {
      await updateTenant(form.id, { code: form.code, name: form.name, remark: form.remark, status: form.status })
      ElMessage.success('更新成功')
    } else {
      await createTenant({ code: form.code, name: form.name, remark: form.remark })
      ElMessage.success('创建成功：租户超管 admin/admin123 已自动生成，请尽快修改密码')
    }
    dialogVisible.value = false
    fetchData()
  } catch {
    // error handled in interceptor
  } finally {
    submitLoading.value = false
  }
}

async function handleDelete(id: number) {
  try {
    await deleteTenant(id)
    ElMessage.success('删除成功')
    fetchData()
  } catch {
    // error handled in interceptor
  }
}

// openAssign 打开“功能分配”：加载平台可分配模板树并勾选该租户当前已分配集合。
async function openAssign(row: any) {
  assignTenant.value = row
  assignTree.value = []
  assignLoaded.value = false
  assignVisible.value = true
  assignLoading.value = true
  try {
    const res: any = await getTenantMenus(row.id)
    assignTree.value = res.data?.tree || []
    assignLoaded.value = true
    await nextTick()
    menuTreeRef.value?.setCheckedKeys?.(res.data?.assigned_ids || [])
  } catch {
    // error handled in interceptor
  } finally {
    assignLoading.value = false
  }
}

// handleAssignSave 提交勾选集合：父节点半选也一并提交，由后端补齐祖先并收敛租户菜单库。
async function handleAssignSave() {
  if (!assignTenant.value || !assignLoaded.value || assignLoading.value) return
  const checked: number[] = menuTreeRef.value?.getCheckedKeys?.() || []
  const half: number[] = menuTreeRef.value?.getHalfCheckedKeys?.() || []
  const ids = Array.from(new Set([...checked, ...half])) as number[]
  assignLoading.value = true
  try {
    await assignTenantMenus(assignTenant.value.id, ids)
    ElMessage.success('功能分配已保存并同步收敛租户菜单与权限')
    assignVisible.value = false
    fetchData()
  } catch {
    // error handled in interceptor
  } finally {
    assignLoading.value = false
  }
}

onMounted(fetchData)
</script>
