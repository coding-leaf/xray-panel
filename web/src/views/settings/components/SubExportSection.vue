<template>
  <div class="space-y-4">
    <!-- 2. 面板公共访问与订阅分发设置 -->
    <div class="p-4 rounded-lg bg-card border border-border space-y-3">
      <h2
        class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono flex items-center gap-1.5"
      >
        <Globe class="w-3.5 h-3.5 text-cyan-400" />
        <span>② 面板公网访问与订阅地址配置</span>
      </h2>
      <p class="text-xs text-muted-foreground">
        指定用户获取订阅链接时使用的基础域名以及节点分享链接中的默认服务器外网连接地址。
      </p>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
        <div>
          <label class="block text-muted-foreground font-medium mb-1">
            面板公网访问 URL (Public URL)
          </label>
          <input
            :value="settings.public_url"
            @input="$emit('patch', 'public_url', ($event.target as HTMLInputElement).value)"
            type="text"
            placeholder="http://IP:9000 或 https://panel.yourdomain.com"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-1">
            用于管理面板外网访问及默认聚合订阅 URL 前缀
          </p>
        </div>

        <div>
          <label class="block text-muted-foreground font-medium mb-1">
            中立提取门户 URL (Portal URL / Worker 代理)
          </label>
          <input
            :value="settings.portal_url"
            @input="$emit('patch', 'portal_url', ($event.target as HTMLInputElement).value)"
            type="text"
            placeholder="https://sub.yourworker.workers.dev"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-1">
            安全提取码专属分发入口（推荐填写 Cloudflare Worker 地址以防封锁；留空自动跟随公网地址）
          </p>
        </div>

        <div>
          <label class="block text-muted-foreground font-medium mb-1">
            节点连接地址 / 默认外网 IP
          </label>
          <input
            :value="settings.sub_domain"
            @input="$emit('patch', 'sub_domain', ($event.target as HTMLInputElement).value)"
            type="text"
            placeholder="node1.yourdomain.com 或 服务器外网IP"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-1">
            若节点监听 0.0.0.0 时以此地址作为分享地址
          </p>
        </div>

        <div>
          <label class="block text-muted-foreground font-medium mb-1">
            全局默认外部公网连接端口 (Public Port)
          </label>
          <input
            :value="settings.public_port"
            @input="
              $emit('patch', 'public_port', Number(($event.target as HTMLInputElement).value))
            "
            type="number"
            placeholder="443"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-1">
            Nginx 前置 443 分流反代时，订阅链接默认下发的外部连接端口（默认 443）
          </p>
        </div>
      </div>
    </div>

    <!-- 3. 订阅导出与客户端展示配置 -->
    <div class="p-4 rounded-lg bg-card border border-border space-y-4">
      <div class="flex items-center justify-between">
        <h2
          class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono flex items-center gap-1.5"
        >
          <Sliders class="w-3.5 h-3.5 text-emerald-400" />
          <span>③ 订阅导出与客户端展示配置</span>
        </h2>
        <Badge variant="outline" class="text-[10px] font-mono">多端格式规范适配</Badge>
      </div>
      <p class="text-xs text-muted-foreground">
        定制订阅下发时的顶部虚拟提示节点、自定义节点命名规则、HTTP 响应元信息以及 Clash / Sing-box
        等客户端配置参数。
      </p>

      <div class="p-3 rounded-md bg-neutral-950 border border-border/80 space-y-3">
        <div class="flex items-center justify-between">
          <div>
            <label class="text-xs font-medium text-foreground block">
              聚合订阅顶部虚拟状态提示节点
            </label>
            <p class="text-[10px] text-muted-foreground mt-0.5">
              在客户端节点列表最顶端前置插入剩余流量与账号有效期提示项（兼容 Base64 / Clash /
              Sing-box，不影响实际代理连接）
            </p>
          </div>
          <input
            type="checkbox"
            :checked="Boolean(settings.sub_show_info_nodes)"
            @change="
              $emit('patch', 'sub_show_info_nodes', ($event.target as HTMLInputElement).checked)
            "
            class="rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer h-4 w-4"
          />
        </div>

        <div v-if="settings.sub_show_info_nodes" class="pt-2 border-t border-border/40">
          <label class="block text-muted-foreground text-xs font-medium mb-1">
            置顶自定义公告内容 (选填)
          </label>
          <input
            :value="settings.sub_custom_announcement"
            @input="
              $emit('patch', 'sub_custom_announcement', ($event.target as HTMLInputElement).value)
            "
            type="text"
            placeholder="例如：📢 欢迎使用，客服 TG 群: @yourgroup"
            class="w-full bg-neutral-900 border border-border rounded-md px-2.5 py-1.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-1">
            若填写，将在流量提示项上方生成
            <code>📢 公告: &lt;内容&gt;</code> 虚拟展示节点；留空则不生成公告。
          </p>
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
        <SubNameTemplateEditor
          :model-value="settings.sub_node_name_template"
          @update:model-value="$emit('patch', 'sub_node_name_template', $event)"
        />

        <div>
          <label class="block text-muted-foreground font-medium mb-1">
            客户端默认 uTLS 指纹 (Fingerprint)
          </label>
          <select
            :value="settings.sub_default_fingerprint"
            @change="
              $emit('patch', 'sub_default_fingerprint', ($event.target as HTMLSelectElement).value)
            "
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring cursor-pointer"
          >
            <option value="chrome">chrome (推荐)</option>
            <option value="firefox">firefox</option>
            <option value="safari">safari</option>
            <option value="random">random (随机)</option>
            <option value="ios">ios</option>
            <option value="android">android</option>
            <option value="edge">edge</option>
          </select>
          <p class="text-[10px] text-muted-foreground mt-1">
            TLS / REALITY 客户端握手伪装指纹缺省值
          </p>
        </div>

        <div>
          <label class="block text-muted-foreground font-medium mb-1">
            订阅合集名称 (Profile-Title)
          </label>
          <input
            :value="settings.sub_profile_title"
            @input="$emit('patch', 'sub_profile_title', ($event.target as HTMLInputElement).value)"
            type="text"
            placeholder="Xray Panel"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-1">
            注入至 HTTP 响应头 <code>Profile-Title</code>，客户端显示的订阅组名称
          </p>
        </div>

        <div>
          <label class="block text-muted-foreground font-medium mb-1">
            自动更新间隔 (Profile-Update-Interval 小时)
          </label>
          <input
            :value="settings.sub_update_interval"
            @input="
              $emit(
                'patch',
                'sub_update_interval',
                Number(($event.target as HTMLInputElement).value)
              )
            "
            type="number"
            min="1"
            placeholder="24"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-1">
            注入至 HTTP 响应头，指示客户端按周期自动拉取更新 (默认 24 小时)
          </p>
        </div>
      </div>

      <div class="pt-2 border-t border-border/40 space-y-3">
        <h3 class="text-xs font-semibold text-foreground font-mono">
          Clash 客户端导出参数 (Clash Overwrite)
        </h3>
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
          <div>
            <label class="block text-muted-foreground font-medium mb-1">
              混合监听端口 (mixed-port)
            </label>
            <input
              :value="settings.sub_clash_mixed_port"
              @input="
                $emit(
                  'patch',
                  'sub_clash_mixed_port',
                  Number(($event.target as HTMLInputElement).value)
                )
              "
              type="number"
              placeholder="7890"
              class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            />
            <p class="text-[10px] text-muted-foreground mt-1">Clash 本地混合代理监听端口</p>
          </div>

          <div>
            <label class="block text-muted-foreground font-medium mb-1">运行模式 (mode)</label>
            <select
              :value="settings.sub_clash_mode"
              @change="$emit('patch', 'sub_clash_mode', ($event.target as HTMLSelectElement).value)"
              class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring cursor-pointer"
            >
              <option value="rule">rule (规则路由分流 - 推荐)</option>
              <option value="global">global (全局代理)</option>
              <option value="direct">direct (全部直连)</option>
            </select>
            <p class="text-[10px] text-muted-foreground mt-1">Clash 启动时的默认分流模式</p>
          </div>

          <div class="flex items-center pt-5 sm:pt-6">
            <label
              class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
            >
              <input
                type="checkbox"
                :checked="Boolean(settings.sub_clash_allow_lan)"
                @change="
                  $emit('patch', 'sub_clash_allow_lan', ($event.target as HTMLInputElement).checked)
                "
                class="rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer h-4 w-4"
              />
              <span class="text-xs text-foreground font-medium">允许局域网连接 (allow-lan)</span>
            </label>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Globe, Sliders } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import SubNameTemplateEditor from './SubNameTemplateEditor.vue'

defineProps<{
  settings: any
}>()

defineEmits<{
  (e: 'patch', key: string, value: unknown): void
}>()
</script>
