import { ref } from 'vue'
import { getSettings, saveSettings, testTelegram as testTelegramApi } from '../../../api'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'

const READONLY_SETTING_KEYS = new Set([
  'xray_service_name',
  'xray_config_path',
  'xray_bin_path',
  'xray_geodata_dir',
  'legacy_path_keys',
  'backup_last_sent_at',
  'backup_last_error',
  'backup_last_size',
])

export function useSystemSettings() {
  const settings = ref<any>({
    xray_service_name: 'xray',
    xray_grpc_addr: '127.0.0.1:8080',
    xray_config_path: '/usr/local/etc/xray/config.json',
    xray_bin_path: '/usr/local/bin/xray',
    xray_geodata_dir: '/usr/local/share/xray',
    xray_log_level: 'warning',
    public_url: '',
    portal_url: '',
    sub_domain: '',
    public_port: 443,
    tg_bot_token: '',
    tg_admin_chat_id: '',
    backup_tg_enabled: false,
    backup_tg_interval_hours: 24,
    ip_limit_auto_suspend: false,
    ip_limit_suspend_minutes: 10,
    ip_limit_alert_cooldown_minutes: 30,
    sub_show_info_nodes: true,
    sub_custom_announcement: '',
    sub_node_name_template: '{remark}',
    sub_profile_title: 'Xray Panel',
    sub_update_interval: 24,
    sub_default_fingerprint: 'chrome',
    sub_clash_mixed_port: 7890,
    sub_clash_allow_lan: false,
    sub_clash_mode: 'rule',
  })

  const saving = ref(false)
  const testingTG = ref(false)
  const settingsLoaded = ref(false)
  const loadError = ref('')
  const legacyPathKeys = ref<string[]>([])

  const fetchSettings = async () => {
    loadError.value = ''
    try {
      const res = await getSettings()
      if (res) {
        const rawLegacy = String(res.legacy_path_keys || '').trim()
        legacyPathKeys.value = rawLegacy
          ? rawLegacy
              .split(',')
              .map((k: string) => k.trim())
              .filter(Boolean)
          : []
        settings.value = {
          ...settings.value,
          ...res,
        }
        if (res.sub_show_info_nodes !== undefined) {
          settings.value.sub_show_info_nodes =
            res.sub_show_info_nodes === true ||
            res.sub_show_info_nodes === 'true' ||
            res.sub_show_info_nodes === '1'
        }
        if (res.sub_clash_allow_lan !== undefined) {
          settings.value.sub_clash_allow_lan =
            res.sub_clash_allow_lan === true ||
            res.sub_clash_allow_lan === 'true' ||
            res.sub_clash_allow_lan === '1'
        }
        if (res.sub_update_interval !== undefined) {
          settings.value.sub_update_interval = Number(res.sub_update_interval) || 24
        }
        if (res.sub_clash_mixed_port !== undefined) {
          settings.value.sub_clash_mixed_port = Number(res.sub_clash_mixed_port) || 7890
        }
        if (res.backup_tg_enabled !== undefined) {
          settings.value.backup_tg_enabled =
            res.backup_tg_enabled === true ||
            res.backup_tg_enabled === 'true' ||
            res.backup_tg_enabled === '1'
        }
        if (res.backup_tg_interval_hours !== undefined) {
          const parsedHours = Number(res.backup_tg_interval_hours)
          settings.value.backup_tg_interval_hours =
            Number.isInteger(parsedHours) && parsedHours >= 1 && parsedHours <= 720
              ? parsedHours
              : 24
        }
        if (res.ip_limit_auto_suspend !== undefined) {
          settings.value.ip_limit_auto_suspend =
            res.ip_limit_auto_suspend === true ||
            res.ip_limit_auto_suspend === 'true' ||
            res.ip_limit_auto_suspend === '1'
        }
        if (res.ip_limit_suspend_minutes !== undefined) {
          const parsedSuspend = Number(res.ip_limit_suspend_minutes)
          settings.value.ip_limit_suspend_minutes =
            Number.isInteger(parsedSuspend) && parsedSuspend >= 1 && parsedSuspend <= 1440
              ? parsedSuspend
              : 10
        }
        if (res.ip_limit_alert_cooldown_minutes !== undefined) {
          const parsedCooldown = Number(res.ip_limit_alert_cooldown_minutes)
          settings.value.ip_limit_alert_cooldown_minutes =
            Number.isInteger(parsedCooldown) && parsedCooldown >= 1 && parsedCooldown <= 1440
              ? parsedCooldown
              : 30
        }
      }
      if (!settings.value.public_url || settings.value.public_url.includes('127.0.0.1')) {
        settings.value.public_url = `${window.location.protocol}//${window.location.host}`
      }
      settingsLoaded.value = true
      loadError.value = ''
    } catch (err) {
      const msg = getErrorMessage(err)
      loadError.value = msg
      console.error(err)
      toast.error('加载系统设置失败：' + msg)
    }
  }

  const saveSystemSettings = async (onAfterSave?: () => Promise<void>) => {
    if (!settingsLoaded.value) {
      toast.error('系统设置尚未加载完成，请先刷新重试')
      return
    }
    const rawHours = settings.value.backup_tg_interval_hours
    const parsedHours = Number(rawHours)
    if (!Number.isInteger(parsedHours) || parsedHours < 1 || parsedHours > 720) {
      toast.error('定时备份周期须为 1~720 之间的整数小时')
      return
    }
    const parsedSuspendMinutes = Number(settings.value.ip_limit_suspend_minutes)
    if (
      !Number.isInteger(parsedSuspendMinutes) ||
      parsedSuspendMinutes < 1 ||
      parsedSuspendMinutes > 1440
    ) {
      toast.error('临时限流冷却时长须为 1~1440 之间的整数分钟')
      return
    }
    const parsedCooldownMinutes = Number(settings.value.ip_limit_alert_cooldown_minutes)
    if (
      !Number.isInteger(parsedCooldownMinutes) ||
      parsedCooldownMinutes < 1 ||
      parsedCooldownMinutes > 1440
    ) {
      toast.error('超限告警冷却时长须为 1~1440 之间的整数分钟')
      return
    }
    saving.value = true
    try {
      const payload: Record<string, any> = Object.fromEntries(
        Object.entries(settings.value).filter(([key]) => !READONLY_SETTING_KEYS.has(key))
      )
      payload.backup_tg_enabled = settings.value.backup_tg_enabled ? 'true' : 'false'
      payload.backup_tg_interval_hours = String(parsedHours)
      payload.ip_limit_auto_suspend = settings.value.ip_limit_auto_suspend ? 'true' : 'false'
      payload.ip_limit_suspend_minutes = String(parsedSuspendMinutes)
      payload.ip_limit_alert_cooldown_minutes = String(parsedCooldownMinutes)
      await saveSettings(payload)
      toast.success('系统与解耦设置已保存并生效')
      await fetchSettings()
      if (onAfterSave) {
        await onAfterSave()
      }
    } catch (err) {
      toast.error('保存失败：' + getErrorMessage(err))
    } finally {
      saving.value = false
    }
  }

  const testTelegram = async () => {
    if (!settings.value.tg_bot_token || !settings.value.tg_admin_chat_id) {
      toast.warning('请先填写 Bot Token 与 Admin Chat ID 并保存')
      return
    }
    testingTG.value = true
    try {
      await testTelegramApi()
      toast.success('测试消息已发送至 Telegram，请在客户端查看')
    } catch (err) {
      toast.error('发送失败：' + getErrorMessage(err))
    } finally {
      testingTG.value = false
    }
  }

  return {
    settings,
    saving,
    testingTG,
    settingsLoaded,
    loadError,
    legacyPathKeys,
    fetchSettings,
    saveSystemSettings,
    testTelegram,
  }
}
