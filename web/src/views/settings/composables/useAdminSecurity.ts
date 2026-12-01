import { ref } from 'vue'
import api from '../../../api'
import { toast } from '../../../utils/toast'

export function useAdminSecurity() {
  const oldPassword = ref('')
  const newPassword = ref('')
  const changingPwd = ref(false)

  const totpEnabled = ref(false)
  const showSetupModal = ref(false)
  const showDisableModal = ref(false)
  const loading2FA = ref(false)
  const enabling2FA = ref(false)
  const disabling2FA = ref(false)
  const totpSetupData = ref({ secret: '', otpauthUrl: '' })
  const setupPasscode = ref('')
  const disablePassword = ref('')
  const disablePasscode = ref('')

  const fetchAdminInfo = async () => {
    try {
      const res: any = await api.get('/auth/info')
      if (res) {
        totpEnabled.value = !!res.totpEnabled
      }
    } catch (err) {
      console.error(err)
    }
  }

  const changePassword = async () => {
    const pwdBytes = new TextEncoder().encode(newPassword.value).length
    if (newPassword.value.length < 8 || pwdBytes > 72) {
      toast.warning('新密码长度须为 8~72 位（UTF-8 不超过 72 字节）')
      return
    }
    changingPwd.value = true
    try {
      const res: any = await api.post('/auth/change-password', {
        oldPassword: oldPassword.value,
        newPassword: newPassword.value,
      })
      if (res?.token) {
        localStorage.setItem('token', res.token)
      }
      toast.success('管理员密码已修改，请牢记新密码')
      oldPassword.value = ''
      newPassword.value = ''
    } catch (err: any) {
      toast.error('修改失败：' + err)
    } finally {
      changingPwd.value = false
    }
  }

  const startSetup2FA = async () => {
    loading2FA.value = true
    try {
      const res: any = await api.get('/auth/2fa/setup')
      totpSetupData.value = {
        secret: res.secret,
        otpauthUrl: res.otpauthUrl,
      }
      setupPasscode.value = ''
      showSetupModal.value = true
    } catch (err: any) {
      toast.error('获取 2FA 密钥失败：' + err)
    } finally {
      loading2FA.value = false
    }
  }

  const confirmEnable2FA = async () => {
    if (setupPasscode.value.length !== 6) {
      toast.warning('请输入完整的 6 位动态验证码')
      return
    }
    enabling2FA.value = true
    try {
      const res: any = await api.post('/auth/2fa/enable', {
        passcode: setupPasscode.value,
      })
      if (res?.token) {
        localStorage.setItem('token', res.token)
      }
      toast.success(res.message || '2FA 双因素认证已开启')
      totpEnabled.value = true
      showSetupModal.value = false
    } catch (err: any) {
      toast.error('开启失败：' + (typeof err === 'string' ? err : '验证码不正确'))
    } finally {
      enabling2FA.value = false
    }
  }

  const confirmDisable2FA = async () => {
    if (!disablePassword.value) {
      toast.warning('请输入密码确认')
      return
    }
    if (!disablePasscode.value || disablePasscode.value.length !== 6) {
      toast.warning('请输入 6 位 2FA 动态码')
      return
    }
    disabling2FA.value = true
    try {
      const res: any = await api.post('/auth/2fa/disable', {
        password: disablePassword.value,
        passcode: disablePasscode.value,
      })
      if (res?.token) {
        localStorage.setItem('token', res.token)
      }
      toast.success(res.message || '2FA 已关闭')
      totpEnabled.value = false
      showDisableModal.value = false
      disablePassword.value = ''
      disablePasscode.value = ''
    } catch (err: any) {
      toast.error('关闭失败：' + (typeof err === 'string' ? err : '密码或验证码错误'))
    } finally {
      disabling2FA.value = false
    }
  }

  return {
    oldPassword,
    newPassword,
    changingPwd,
    totpEnabled,
    showSetupModal,
    showDisableModal,
    loading2FA,
    enabling2FA,
    disabling2FA,
    totpSetupData,
    setupPasscode,
    disablePassword,
    disablePasscode,
    fetchAdminInfo,
    changePassword,
    startSetup2FA,
    confirmEnable2FA,
    confirmDisable2FA,
  }
}
