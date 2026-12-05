<template>
  <div :class="activeTab === 'audit' ? 'space-y-4' : 'space-y-4 max-w-4xl'">
    <div
      class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2 flex-wrap">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">
            {{ activeTab === 'audit' ? '面板操作审计日志' : '系统设置与核心解耦配置' }}
          </h1>
          <Badge variant="outline" class="text-[10px] font-mono">
            {{ activeTab === 'audit' ? 'SQLite WAL 审计轨迹' : '零硬编码 / 官方标准托管' }}
          </Badge>
        </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          {{
            activeTab === 'audit'
              ? '全站管理员操作审计轨迹与配置变更明细，独立于节点上下文'
              : '配置 Xray Systemd 服务路径、订阅公共域名、Telegram 告警、数据库热备与管理员安全凭证'
          }}
        </p>
      </div>

      <Button
        v-if="activeTab === 'config'"
        variant="default"
        size="sm"
        :loading="saving"
        @click="handleSaveSettings"
      >
        <Save class="w-3.5 h-3.5 mr-1" />
        <span>{{ saving ? '保存中...' : '保存全部设置' }}</span>
      </Button>
    </div>

    <div class="flex items-center justify-between gap-2">
      <div
        role="tablist"
        aria-label="系统与审计视图切换"
        class="bg-neutral-900 p-0.5 rounded-md border border-border inline-flex"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'config'"
          class="px-3 py-1.5 rounded text-xs font-semibold transition-all flex items-center gap-1.5"
          :class="
            activeTab === 'config'
              ? 'bg-neutral-800 text-foreground shadow-sm border border-border/80'
              : 'text-muted-foreground hover:text-foreground border border-transparent'
          "
          @click="switchTab('config')"
        >
          <Sliders class="w-3.5 h-3.5" />
          <span>系统配置</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'audit'"
          class="px-3 py-1.5 rounded text-xs font-semibold transition-all flex items-center gap-1.5"
          :class="
            activeTab === 'audit'
              ? 'bg-purple-950/60 text-purple-300 border border-purple-800/50'
              : 'text-muted-foreground hover:text-foreground border border-transparent'
          "
          @click="switchTab('audit')"
        >
          <ShieldCheck class="w-3.5 h-3.5" />
          <span>操作审计日志</span>
        </button>
      </div>
    </div>

    <AuditLogsPanel v-if="activeTab === 'audit'" />

    <div v-else class="space-y-4">
      <SystemCoreSection
        :settings="settings"
        :legacy-path-keys="legacyPathKeys"
        :geodata-status="geodataStatus"
        :updating-geo="updatingGeo"
        :geo-progress="geoProgress"
        @patch="patchSetting"
        @update-geo="updateGeoData"
      />

      <SubExportSection :settings="settings" @patch="patchSetting" />

      <TelegramSection
        :settings="settings"
        :testing="testingTG"
        @patch="patchSetting"
        @test="testTelegram"
      />

      <IpLimitPolicySection :settings="settings" @patch="patchSetting" />

      <DatabaseBackupSection
        :settings="settings"
        :status="backup.status.value"
        :loading-status="backup.loadingStatus.value"
        :downloading-format="backup.downloadingFormat.value"
        :sending-telegram="backup.sendingTelegram.value"
        :verifying="backup.verifying.value"
        :verify-result="backup.verifyResult.value"
        :verify-error="backup.verifyError.value"
        :verified-file-name="backup.verifiedFileName.value"
        @patch="patchSetting"
        @refresh="backup.fetchBackupStatus"
        @download="backup.downloadBackup"
        @send-telegram="backup.pushBackupToTelegram"
        @verify-file="backup.verifyBackupFile"
        @clear-verify="backup.clearVerifyResult"
      />

      <SecurityAuthSection
        v-model:old-password="adminSec.oldPassword.value"
        v-model:new-password="adminSec.newPassword.value"
        :changing-pwd="adminSec.changingPwd.value"
        :totp-enabled="adminSec.totpEnabled.value"
        :loading2-f-a="adminSec.loading2FA.value"
        @change-password="adminSec.changePassword"
        @start-setup2-f-a="adminSec.startSetup2FA"
        @open-disable2-f-a="adminSec.showDisableModal.value = true"
      />

      <TotpSetupModal
        v-if="adminSec.showSetupModal.value"
        v-model="adminSec.showSetupModal.value"
        v-model:passcode="adminSec.setupPasscode.value"
        :totp-setup-data="adminSec.totpSetupData.value"
        :enabling="adminSec.enabling2FA.value"
        @confirm="adminSec.confirmEnable2FA"
      />

      <TotpDisableModal
        v-if="adminSec.showDisableModal.value"
        v-model="adminSec.showDisableModal.value"
        v-model:password="adminSec.disablePassword.value"
        v-model:passcode="adminSec.disablePasscode.value"
        :disabling="adminSec.disabling2FA.value"
        @confirm="adminSec.confirmDisable2FA"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, onActivated, onDeactivated } from 'vue'

defineOptions({ name: 'SettingsView' })
import { useRoute, useRouter } from 'vue-router'
import { Save, ShieldCheck, Sliders } from 'lucide-vue-next'
import Badge from '../components/ui/Badge.vue'
import Button from '../components/ui/Button.vue'
import { useAdminSecurity } from './settings/composables/useAdminSecurity'
import { useDatabaseBackup } from './settings/composables/useDatabaseBackup'
import { useMasterGeoData } from './settings/composables/useMasterGeoData'
import { useSystemSettings } from './settings/composables/useSystemSettings'
import DatabaseBackupSection from './settings/components/DatabaseBackupSection.vue'
import IpLimitPolicySection from './settings/components/IpLimitPolicySection.vue'
import SecurityAuthSection from './settings/components/SecurityAuthSection.vue'
import SubExportSection from './settings/components/SubExportSection.vue'
import SystemCoreSection from './settings/components/SystemCoreSection.vue'
import TelegramSection from './settings/components/TelegramSection.vue'

const AuditLogsPanel = defineAsyncComponent(() => import('./logs/components/AuditLogsPanel.vue'))
const TotpSetupModal = defineAsyncComponent(
  () => import('./settings/components/TotpSetupModal.vue')
)
const TotpDisableModal = defineAsyncComponent(
  () => import('./settings/components/TotpDisableModal.vue')
)

const route = useRoute()
const router = useRouter()

const activeTab = computed<'config' | 'audit'>(() =>
  route.query.tab === 'audit' ? 'audit' : 'config'
)
const switchTab = (tab: 'config' | 'audit') => {
  if (activeTab.value !== tab) void router.replace({ query: { tab } })
}

const {
  settings,
  saving,
  testingTG,
  legacyPathKeys,
  fetchSettings,
  saveSystemSettings,
  testTelegram,
} = useSystemSettings()
const { geodataStatus, updatingGeo, geoProgress, fetchGeoStatus, updateGeoData } =
  useMasterGeoData()
const backup = useDatabaseBackup()
const adminSec = useAdminSecurity()
const handleSaveSettings = () =>
  saveSystemSettings(async () => {
    await Promise.all([fetchGeoStatus(), backup.fetchBackupStatus()])
  })
const patchSetting = (key: string, value: unknown) => {
  settings.value[key] = value
}

let isDeactivated = false

onMounted(() => {
  void fetchSettings()
  void adminSec.fetchAdminInfo()
  void fetchGeoStatus()
  void backup.fetchBackupStatus()
})

onActivated(() => {
  if (!isDeactivated) return
  isDeactivated = false
  void fetchSettings()
  void adminSec.fetchAdminInfo()
  void fetchGeoStatus()
  void backup.fetchBackupStatus()
})

onDeactivated(() => {
  isDeactivated = true
})
</script>
