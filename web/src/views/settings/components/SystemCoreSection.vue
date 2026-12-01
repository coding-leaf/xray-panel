<template>
  <div class="p-4 rounded-lg bg-card border border-border space-y-3">
    <div class="flex items-center justify-between">
      <h2
        class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono flex items-center gap-1.5"
      >
        <Cpu class="w-3.5 h-3.5 text-brand-400" />
        <span>① Xray 核心解耦与 Systemd 托管环境</span>
      </h2>
      <span class="text-[11px] text-muted-foreground font-mono">遵循 Linux 官方标准默认规范</span>
    </div>
    <p class="text-xs text-muted-foreground">
      面板与 Xray 核心完全解耦。出于运行期安全边界考虑，核心路径与 Systemd
      服务名仅支持通过启动参数或环境变量配置（此处只读展示）；gRPC 地址与运行日志等级仍可在线调整。
    </p>

    <div
      v-if="legacyPathKeys.length > 0"
      class="p-2.5 rounded-md bg-amber-500/10 border border-amber-500/25 text-amber-200/90 text-[11px] flex items-start gap-2"
    >
      <AlertTriangle class="w-3.5 h-3.5 text-amber-400 shrink-0 mt-0.5" />
      <div class="space-y-0.5 leading-relaxed">
        <p class="font-medium text-amber-200">检测到旧版本数据库路径配置（已平滑兼容沿用）</p>
        <p class="text-amber-200/80">
          当前沿用旧版数据库中的
          <code class="font-mono text-amber-100">{{ legacyPathKeys.join(', ') }}</code>
          配置。建议后续迁至启动参数或环境变量（<code class="font-mono">XRAY_BIN_PATH</code> /
          <code class="font-mono">XRAY_CONFIG_PATH</code> /
          <code class="font-mono">SERVICE_NAME</code> /
          <code class="font-mono">XRAY_GEODATA_DIR</code>）。
        </p>
      </div>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
      <div>
        <div class="flex items-center justify-between gap-2 mb-1">
          <label class="text-muted-foreground font-medium">Systemd 服务名称 (Service Name)</label>
          <span
            class="text-[10px] font-mono px-1.5 py-0.2 rounded bg-neutral-900 border border-border/80 text-muted-foreground"
            >只读 · 环境变量</span
          >
        </div>
        <input
          :value="settings.xray_service_name"
          type="text"
          readonly
          aria-readonly="true"
          placeholder="xray"
          class="w-full bg-neutral-900/60 border border-border/70 rounded-md px-2.5 py-1.5 text-muted-foreground font-mono cursor-not-allowed focus:outline-none"
        />
        <p class="text-[10px] text-muted-foreground mt-1">
          仅启动参数 / 环境变量 <code>SERVICE_NAME</code> 可配（例如：<code>xray</code> 或
          <code>xray.service</code>）
        </p>
      </div>

      <div>
        <label class="block text-muted-foreground font-medium mb-1">Xray gRPC API 监听地址</label>
        <input
          :value="settings.xray_grpc_addr"
          @input="$emit('patch', 'xray_grpc_addr', ($event.target as HTMLInputElement).value)"
          type="text"
          placeholder="127.0.0.1:8080"
          class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
        />
        <p class="text-[10px] text-muted-foreground mt-1">
          需与 config.json 中 api.listen 保持一致
        </p>
      </div>

      <div>
        <div class="flex items-center justify-between gap-2 mb-1">
          <label class="text-muted-foreground font-medium">Xray 配置文件路径 (Config Path)</label>
          <span
            class="text-[10px] font-mono px-1.5 py-0.2 rounded bg-neutral-900 border border-border/80 text-muted-foreground"
            >只读 · 环境变量</span
          >
        </div>
        <input
          :value="settings.xray_config_path"
          type="text"
          readonly
          aria-readonly="true"
          placeholder="/usr/local/etc/xray/config.json"
          class="w-full bg-neutral-900/60 border border-border/70 rounded-md px-2.5 py-1.5 text-muted-foreground font-mono cursor-not-allowed focus:outline-none"
        />
        <p class="text-[10px] text-muted-foreground mt-1">
          仅启动参数 / 环境变量
          <code>XRAY_CONFIG_PATH</code>
          可配（官方路径：<code>/usr/local/etc/xray/config.json</code>）
        </p>
      </div>

      <div>
        <div class="flex items-center justify-between gap-2 mb-1">
          <label class="text-muted-foreground font-medium"
            >Xray 二进制可执行文件 (Binary Path)</label
          >
          <span
            class="text-[10px] font-mono px-1.5 py-0.2 rounded bg-neutral-900 border border-border/80 text-muted-foreground"
            >只读 · 环境变量</span
          >
        </div>
        <input
          :value="settings.xray_bin_path"
          type="text"
          readonly
          aria-readonly="true"
          placeholder="/usr/local/bin/xray"
          class="w-full bg-neutral-900/60 border border-border/70 rounded-md px-2.5 py-1.5 text-muted-foreground font-mono cursor-not-allowed focus:outline-none"
        />
        <p class="text-[10px] text-muted-foreground mt-1">
          仅启动参数 / 环境变量
          <code>XRAY_BIN_PATH</code> 可配（官方路径：<code>/usr/local/bin/xray</code>）
        </p>
      </div>

      <div>
        <div class="flex items-center justify-between gap-2 mb-1">
          <label class="text-muted-foreground font-medium">GeoData 规则库存储目录</label>
          <span
            class="text-[10px] font-mono px-1.5 py-0.2 rounded bg-neutral-900 border border-border/80 text-muted-foreground"
            >只读 · 环境变量</span
          >
        </div>
        <input
          :value="settings.xray_geodata_dir"
          type="text"
          readonly
          aria-readonly="true"
          placeholder="/usr/local/share/xray"
          class="w-full bg-neutral-900/60 border border-border/70 rounded-md px-2.5 py-1.5 text-muted-foreground font-mono cursor-not-allowed focus:outline-none"
        />
        <p class="text-[10px] text-muted-foreground mt-1">
          仅启动参数 / 环境变量
          <code>XRAY_GEODATA_DIR</code> 可配（官方路径：<code>/usr/local/share/xray</code>）
        </p>
      </div>

      <div>
        <label class="block text-muted-foreground font-medium mb-1">
          Xray 运行日志等级 (LogLevel)
        </label>
        <select
          :value="settings.xray_log_level"
          @change="$emit('patch', 'xray_log_level', ($event.target as HTMLSelectElement).value)"
          class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring cursor-pointer"
        >
          <option value="warning">warning (警告 - 默认推荐)</option>
          <option value="info">info (信息 - 包含连接生命周期)</option>
          <option value="debug">debug (调试 - 详细排错)</option>
          <option value="error">error (仅严重错误)</option>
          <option value="none">none (静音 - 关闭日志输出)</option>
        </select>
        <p class="text-[10px] text-muted-foreground mt-1">
          控制 Xray 核心运行与错误日志详细程度，修改后平滑重载生效
        </p>
      </div>
    </div>

    <MasterGeoDataCard
      :geodata-status="geodataStatus"
      :geodata-dir="settings.xray_geodata_dir"
      :updating-geo="updatingGeo"
      :geo-progress="geoProgress"
      @update="$emit('updateGeo')"
    />
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, Cpu } from 'lucide-vue-next'
import MasterGeoDataCard from './MasterGeoDataCard.vue'

defineProps<{
  settings: any
  legacyPathKeys: string[]
  geodataStatus: any
  updatingGeo: boolean
  geoProgress: any
}>()

defineEmits<{
  (e: 'updateGeo'): void
  (e: 'patch', key: string, value: unknown): void
}>()
</script>
