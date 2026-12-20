<template>
  <div class="login-container">
    <div class="login-card">
      <h2 class="login-title">Plinth Admin</h2>
      <p class="login-subtitle">后台管理系统</p>
      <el-form ref="formRef" :model="form" :rules="rules" @keyup.enter="handleLogin">
        <el-form-item v-if="showTenantSelect" prop="tenantCode">
          <el-select
            v-model="form.tenantCode"
            placeholder="租户（可留空自动匹配，同名账号请选择）"
            size="large"
            clearable
            filterable
            style="width: 100%"
          >
            <el-option label="自动匹配（默认）" value="" />
            <el-option
              v-for="t in tenantOptions"
              :key="t.code"
              :value="t.code"
              :label="t.code === 'platform' ? '平台（平台管理员）' : `${t.name}（${t.code}）`"
            />
          </el-select>
        </el-form-item>
        <el-form-item prop="username">
          <el-input v-model="form.username" placeholder="用户名" :prefix-icon="User" size="large" />
        </el-form-item>
        <el-form-item prop="password">
          <el-input
            v-model="form.password"
            type="password"
            placeholder="密码"
            :prefix-icon="Lock"
            size="large"
            show-password
          />
        </el-form-item>
        <el-form-item v-if="captchaEnabled" prop="captchaCode">
          <div class="captcha-row">
            <el-input
              v-model="form.captchaCode"
              placeholder="验证码"
              size="large"
              maxlength="4"
              autocomplete="off"
            />
            <img
              v-if="captchaImage"
              :src="captchaImage"
              class="captcha-image"
              alt="验证码"
              title="点击刷新"
              @click="loadCaptcha"
            />
          </div>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" size="large" :loading="loading" @click="handleLogin" style="width: 100%">
            登 录
          </el-button>
        </el-form-item>
      </el-form>
      <p v-if="isDev" class="login-hint">默认账号: admin / admin123</p>
    </div>

    <!-- 多租户同名账号：系统无法自动确定时弹出，让用户点选一次后自动重试登录 -->
    <el-dialog v-model="tenantDialogVisible" title="选择租户" width="360px" :close-on-click-modal="false">
      <p style="margin-top: 0; color: #606266; font-size: 14px">
        检测到多个租户存在“{{ form.username }}”账号，请选择要登录的租户：
      </p>
      <div style="display: flex; flex-direction: column; gap: 8px">
        <el-button
          v-for="t in tenantCandidates"
          :key="t.code"
          type="primary"
          plain
          @click="chooseTenant(t.code)"
        >
          {{ t.code === 'platform' ? '平台（平台管理员）' : `${t.name}（${t.code}）` }}
        </el-button>
      </div>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { User, Lock } from '@element-plus/icons-vue'
import { ElMessage, type FormInstance } from 'element-plus'
import { useUserStore } from '@/store/user'
import { getPublicTenants, type PublicTenant } from '@/api/tenant'
import { getCaptcha } from '@/api/auth'
import { CODE_CAPTCHA_INVALID, CODE_TENANT_SELECT_REQUIRED } from '@/constants'

const router = useRouter()
const userStore = useUserStore()
const formRef = ref<FormInstance>()
const loading = ref(false)
const isDev = import.meta.env.DEV
const tenantOptions = ref<PublicTenant[]>([])
const tenantCandidates = ref<PublicTenant[]>([])
const tenantDialogVisible = ref(false)
// 单租户模式（后端 TENANCY_ENABLED=false）下 /api/tenants 只返回平台租户一项，
// 此时不展示租户选择下拉，直接走默认平台登录。
const showTenantSelect = computed(() => tenantOptions.value.some((t) => t.code !== 'platform'))

// 图形验证码：服务端可配置关闭（data.enabled=false），此时不展示、也不提交验证码字段。
const captchaEnabled = ref(false)
const captchaId = ref('')
const captchaImage = ref('')

// 租户为可选项：留空由系统自动匹配——默认平台；平台无此账号且全局唯一时自动进入对应租户；
// 只有当多个租户存在同名账号（系统无法确定）时，才会弹出“选择租户”让你点选一次。
const form = reactive({ tenantCode: '', username: '', password: '', captchaCode: '' })
const rules = {
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
  captchaCode: [
    {
      validator: (_rule: unknown, value: string, callback: (err?: Error) => void) => {
        if (captchaEnabled.value && !String(value || '').trim()) {
          callback(new Error('请输入验证码'))
        } else {
          callback()
        }
      },
      trigger: 'blur',
    },
  ],
}

async function loadTenants() {
  try {
    const res: any = await getPublicTenants()
    tenantOptions.value = res.data || []
  } catch {
    // 拉取失败不阻塞登录：仍可走“自动匹配”方式登录
  }
}

async function loadCaptcha() {
  try {
    const res: any = await getCaptcha()
    const data = res.data || {}
    captchaEnabled.value = !!data.enabled
    if (data.enabled) {
      captchaId.value = data.captcha_id || ''
      captchaImage.value = data.image || ''
    }
  } catch {
    // 拉取失败不阻塞登录：若服务端要求验证码，登录会返回 CODE_CAPTCHA_INVALID，届时再补拉。
  }
}

async function performLogin(tenantCode?: string) {
  await formRef.value?.validate()
  loading.value = true
  try {
    const payload: {
      username: string
      password: string
      tenant_code?: string
      captcha_id?: string
      captcha_code?: string
    } = {
      username: form.username,
      password: form.password,
    }
    const tc = tenantCode || form.tenantCode
    if (tc) payload.tenant_code = tc
    if (captchaEnabled.value) {
      payload.captcha_id = captchaId.value
      payload.captcha_code = form.captchaCode.trim()
    }
    await userStore.login(payload)
    ElMessage.success('登录成功')
    router.push('/')
    return true
  } catch (e: any) {
    if (e?.code === CODE_TENANT_SELECT_REQUIRED) {
      // 多租户同名：展示候选租户，选中后自动重试（密码已在表单中，无需重输）。
      tenantCandidates.value = e?.data || []
      tenantDialogVisible.value = true
    }
    if (e?.code === CODE_CAPTCHA_INVALID) {
      // 服务端要求验证码但前端还没展示（例如首屏拉取失败）：补拉一张并显示输入框。
      captchaEnabled.value = true
    }
    // 验证码是一次性的：任何一次登录失败后都换一张，避免拿已消费的验证码重试。
    if (captchaEnabled.value) {
      form.captchaCode = ''
      void loadCaptcha()
    }
    return false
  } finally {
    loading.value = false
  }
}

function handleLogin() {
  return performLogin(form.tenantCode || undefined)
}

async function chooseTenant(code: string) {
  tenantDialogVisible.value = false
  form.tenantCode = code
  if (captchaEnabled.value) {
    // 上一步的验证码已被那次尝试消费，需输入新验证码后重新登录。
    ElMessage.info('已选择租户，请输入新的验证码后重新登录')
    return
  }
  await performLogin(code)
}

onMounted(() => {
  loadTenants()
  loadCaptcha()
})
</script>

<style scoped>
.login-container {
  height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(135deg, #667eea 0%, #764ba2 100%);
}
.login-card {
  width: 400px;
  padding: 40px;
  background: #fff;
  border-radius: 12px;
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.15);
}
.login-title {
  text-align: center;
  font-size: 28px;
  color: #303133;
  margin: 0 0 4px;
}
.login-subtitle {
  text-align: center;
  color: #909399;
  margin: 0 0 32px;
  font-size: 14px;
}
.login-hint {
  text-align: center;
  color: #c0c4cc;
  font-size: 12px;
  margin-top: 16px;
}
.captcha-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.captcha-image {
  width: 120px;
  height: 40px;
  flex: none;
  cursor: pointer;
  border-radius: 4px;
  border: 1px solid #dcdfe6;
}
</style>
