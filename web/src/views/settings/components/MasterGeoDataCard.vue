<template>
  <div class="pt-3 border-t border-border/60 space-y-2.5">
    <div class="p-3 rounded-md bg-neutral-950 border border-border flex flex-col gap-2.5">
      <div class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3">
        <div class="flex items-center gap-2.5 min-w-0">
          <div class="p-2 rounded bg-card border border-border text-foreground shrink-0">
            <Database class="w-4 h-4 text-cyan-400" />
          </div>
          <div class="space-y-0.5 text-xs min-w-0">
            <div class="flex items-center gap-2 flex-wrap">
              <span class="font-semibold text-foreground">
                本机 Master GeoData 规则库 (geoip.dat &amp; geosite.dat)
              </span>
              <span
                class="px-1.5 py-0.2 rounded text-[10px] font-mono bg-card border border-border text-cyan-400"
              >
                {{ geodataStatus?.platform || 'Xray Core' }}
              </span>
            </div>
            <p class="text-[11px] text-muted-foreground font-mono break-all">
              GeoIP:
              {{
                geodataStatus?.geoipExists
                  ? `${(geodataStatus.geoipSize / 1048576).toFixed(2)} MB`
                  : '未找到'
              }}
              | GeoSite:
              {{
                geodataStatus?.geositeExists
                  ? `${(geodataStatus.geositeSize / 1048576).toFixed(2)} MB`
                  : '未找到'
              }}
              | 路径：{{ geodataStatus?.targetDirectory || geodataDir || './' }}
            </p>
            <p class="text-[10px] text-muted-foreground">
              仅维护本机 Master 规则库；远端节点请前往「节点管理 -> 运维抽屉」按需下发更新。
            </p>
          </div>
        </div>

        <Button
          variant="secondary"
          size="sm"
          :loading="updatingGeo"
          :disabled="updatingGeo"
          @click="$emit('update')"
          class="shrink-0"
        >
          <RotateCw class="w-3.5 h-3.5 mr-1.5" :class="{ 'animate-spin': updatingGeo }" />
          <span>{{ updatingGeo ? '规则库升级中...' : '一键升级规则库' }}</span>
        </Button>
      </div>

      <div
        v-if="updatingGeo || (geoProgress.percentage > 0 && geoProgress.percentage < 100)"
        class="p-2.5 bg-card rounded-md border border-border space-y-1.5 transition-all"
      >
        <div class="flex items-center justify-between text-xs font-mono">
          <div class="flex items-center gap-2 min-w-0">
            <span
              class="w-1.5 h-1.5 rounded-full shrink-0"
              :class="updatingGeo ? 'bg-cyan-400 animate-ping' : 'bg-emerald-400'"
            ></span>
            <span class="text-muted-foreground text-[11px] truncate">
              {{ geoProgress.message || '正在准备下载...' }}
            </span>
          </div>
          <span class="font-bold text-cyan-400 text-xs shrink-0">
            {{ geoProgress.percentage }}%
          </span>
        </div>

        <div
          class="w-full h-1.5 bg-neutral-900 rounded-full overflow-hidden border border-border/60"
        >
          <div
            class="h-full rounded-full bg-cyan-500 transition-all duration-300"
            :style="{ width: `${geoProgress.percentage}%` }"
          ></div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Database, RotateCw } from 'lucide-vue-next'
import Button from '../../../components/ui/Button.vue'

defineProps<{
  geodataStatus: any
  geodataDir?: string
  updatingGeo: boolean
  geoProgress: any
}>()

defineEmits<{
  (e: 'update'): void
}>()
</script>
