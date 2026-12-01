<template>
  <Drawer
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    :title="isEditing ? `编辑分流规则 #${editingIndex + 1}` : '添加分流规则'"
    description="从已有的入站与出站标签中动态绑定，配置即时暂存"
    width="w-full sm:max-w-xl md:max-w-2xl"
  >
    <form id="rule-form" @submit.prevent="$emit('save', localForm)" class="space-y-4 text-xs">
      <div>
        <label class="block text-foreground mb-1 font-medium">规则标识 / 备注 (Tag，可选)</label>
        <input
          v-model="localForm.tag"
          type="text"
          placeholder="例如：block-ads, proxy-google, route-vip"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
        />
        <p class="text-[10px] text-muted-foreground mt-0.5">为该规则指定便于识别的标识或备注信息</p>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div>
          <div class="flex items-center justify-between mb-1">
            <label class="text-foreground font-medium">路由目标 (Target)</label>
            <div class="flex items-center gap-2 text-[11px] font-mono">
              <label class="inline-flex items-center gap-1 cursor-pointer">
                <input
                  type="radio"
                  v-model="localForm.targetType"
                  value="outbound"
                  class="text-cyan-500"
                />
                <span>出站</span>
              </label>
              <label class="inline-flex items-center gap-1 cursor-pointer">
                <input
                  type="radio"
                  v-model="localForm.targetType"
                  value="balancer"
                  class="text-cyan-500"
                />
                <span>负载均衡组</span>
              </label>
            </div>
          </div>

          <div v-if="localForm.targetType === 'outbound'" class="space-y-1.5">
            <select
              v-model="localForm.outboundTag"
              class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            >
              <option v-for="tag in availableOutboundTags" :key="tag" :value="tag">
                {{ tag }}
              </option>
              <option value="__custom__">+ 手动输入自定义 Tag</option>
            </select>
            <input
              v-if="
                localForm.outboundTag === '__custom__' ||
                !availableOutboundTags.includes(localForm.outboundTag)
              "
              v-model="localForm.customOutboundTag"
              type="text"
              placeholder="输入自定义 OutboundTag"
              class="w-full bg-neutral-950 border border-border rounded-md px-3 py-1.5 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </div>

          <div v-else class="space-y-1">
            <input
              v-model="localForm.balancerTag"
              type="text"
              placeholder="例如：balancer-all, lb-us"
              class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
            />
            <p class="text-[10px] text-muted-foreground">
              将流量导向配置中定义的负载均衡组 (balancerTag)
            </p>
          </div>
        </div>

        <div>
          <label class="block text-foreground mb-1 font-medium">来源入站 (InboundTag 可选)</label>
          <select
            v-model="localForm.selectedInboundTag"
            @change="onSelectInboundTag"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          >
            <option value="">全部入站 (默认不限制)</option>
            <option v-for="tag in availableInboundTags" :key="tag" :value="tag">{{ tag }}</option>
          </select>
          <input
            v-model="localForm.inboundTagsStr"
            type="text"
            placeholder="或用逗号隔开多个入站Tag (如 api, vless-reality)"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-1.5 mt-1.5 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>
      </div>

      <div>
        <label class="block text-foreground mb-1 font-medium">
          域名匹配算法 (domainMatcher，可选)
        </label>
        <select
          v-model="localForm.domainMatcher"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
        >
          <option value="">默认 (跟随核心全局设置)</option>
          <option value="hybrid">hybrid (混合双模匹配 - 推荐)</option>
          <option value="linear">linear (线性规则匹配)</option>
          <option
            v-if="
              localForm.domainMatcher && !['hybrid', 'linear'].includes(localForm.domainMatcher)
            "
            :value="localForm.domainMatcher"
          >
            {{ localForm.domainMatcher }} (保留已有)
          </option>
        </select>
        <p class="text-[10px] text-muted-foreground mt-0.5">
          Xray 域名匹配加速算法，留空使用全局设置
        </p>
      </div>

      <div>
        <label class="block text-foreground mb-1 font-medium">
          VLESS 协议路由匹配 (vlessRoute，可选)
        </label>
        <input
          v-model="localForm.vlessRoute"
          type="text"
          placeholder="例如：1 或 2 或 1,2 或 100-200 (匹配客户端 VLESS UUID 中携带的 16 位路由编号)"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
        />
        <p class="text-[10px] text-muted-foreground mt-0.5">
          Xray 官方 VLESS 协议级多节点路由分流条件，支持单值、列表或范围匹配
        </p>
      </div>

      <div>
        <label class="block text-foreground mb-1 font-medium">
          用户匹配列表 (User，可选，多个用逗号或换行隔开)
        </label>
        <input
          v-model="localForm.userStr"
          type="text"
          placeholder="user1@example.com, user2@example.com (匹配指定用户的 Email 分流)"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
        />
        <p class="text-[10px] text-muted-foreground mt-0.5">
          按用户 Email 进行分流（支持多用户分流至指定出口）
        </p>
      </div>

      <div>
        <label class="block text-foreground mb-1 font-medium">
          域名匹配列表 (Domain，多个用逗号或换行隔开)
        </label>
        <textarea
          v-model="localForm.domainStr"
          rows="3"
          placeholder="geosite:category-ads-all, geosite:cn, domain:google.com"
          class="w-full bg-neutral-950 border border-border rounded-md p-2.5 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring leading-relaxed"
        ></textarea>
      </div>

      <div>
        <label class="block text-foreground mb-1 font-medium">
          IP 匹配列表 (IP，多个用逗号或换行隔开)
        </label>
        <textarea
          v-model="localForm.ipStr"
          rows="3"
          placeholder="geoip:cn, geoip:private, 192.168.0.0/16"
          class="w-full bg-neutral-950 border border-border rounded-md p-2.5 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring leading-relaxed"
        ></textarea>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div>
          <label class="block text-foreground mb-1 font-medium">
            客户端源 IP / CIDR (Source，可选)
          </label>
          <textarea
            v-model="localForm.sourceStr"
            rows="2"
            placeholder="例如：192.168.1.0/24, 10.0.0.1, geoip:private"
            class="w-full bg-neutral-950 border border-border rounded-md p-2.5 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring leading-relaxed"
          ></textarea>
          <p class="text-[10px] text-muted-foreground mt-0.5">
            根据客户端来源 IP/CIDR 分流，多个用逗号或换行隔开
          </p>
        </div>

        <div>
          <label class="block text-foreground mb-1 font-medium">
            客户端源端口 (SourcePort，可选)
          </label>
          <input
            v-model="localForm.sourcePort"
            type="text"
            placeholder="例如：1024-65535 或 50000"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-0.5">客户端源端口范围或单端口</p>
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div>
          <label class="block text-foreground mb-1 font-medium">端口 (Port)</label>
          <input
            v-model="localForm.port"
            type="text"
            placeholder="25 或 80,443 或 1-1024"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>
        <div>
          <label class="block text-foreground mb-1 font-medium">传输层协议 (Network)</label>
          <select
            v-model="localForm.network"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          >
            <option value="">全部 (TCP + UDP)</option>
            <option value="tcp">仅 TCP</option>
            <option value="udp">仅 UDP</option>
          </select>
        </div>
        <div>
          <label class="block text-foreground mb-1 font-medium">应用协议 (Protocol)</label>
          <input
            v-model="localForm.protocolStr"
            type="text"
            placeholder="bittorrent, http, tls"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>
      </div>
    </form>

    <template #footer>
      <Button variant="secondary" size="sm" @click="$emit('update:modelValue', false)">取消</Button>
      <Button type="submit" form="rule-form" variant="default" size="sm">
        <span>确认并暂存</span>
      </Button>
    </template>
  </Drawer>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import Button from '../../../components/ui/Button.vue'
import Drawer from '../../../components/ui/Drawer.vue'
import { parseRuleArray } from '../composables/useRoutingRules'
import type { RuleFormData } from '../types'

const props = defineProps<{
  modelValue: boolean
  isEditing: boolean
  editingIndex: number
  form: RuleFormData
  availableOutboundTags: string[]
  availableInboundTags: string[]
}>()

defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'save', form: RuleFormData): void
}>()

const localForm = ref<RuleFormData>({ ...props.form })

watch(
  () => [props.modelValue, props.form],
  () => {
    if (props.modelValue) {
      localForm.value = { ...props.form }
    }
  },
  { immediate: true }
)

const onSelectInboundTag = () => {
  if (!localForm.value.selectedInboundTag) return
  const current = parseRuleArray(localForm.value.inboundTagsStr) || []
  if (!current.includes(localForm.value.selectedInboundTag)) {
    current.push(localForm.value.selectedInboundTag)
    localForm.value.inboundTagsStr = current.join(', ')
  }
}
</script>
