import { computed, onUnmounted, ref, shallowRef, type Ref } from 'vue'
import { getInbounds, getOutbounds, getRouting, saveRouting } from '../../../api'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'
import { confirmDialog } from '../../../utils/confirm'
import { buildPresetData } from '../presets'
import type {
  RoutingConfig,
  RoutingPresetData,
  RoutingPresetType,
  RoutingRule,
  RuleFormData,
} from '../types'

const createEmptyRuleForm = (defaultOutbound = 'direct'): RuleFormData => ({
  tag: '',
  targetType: 'outbound',
  outboundTag: defaultOutbound,
  customOutboundTag: '',
  balancerTag: '',
  domainMatcher: '',
  selectedInboundTag: '',
  inboundTagsStr: '',
  vlessRoute: '',
  userStr: '',
  domainStr: '',
  ipStr: '',
  sourceStr: '',
  sourcePort: '',
  port: '',
  network: '',
  protocolStr: '',
})

export const parseRuleArray = (str: string) => {
  if (!str) return undefined
  const items = str
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter((s) => s)
  return items.length > 0 ? items : undefined
}

export interface UseRoutingRulesOptions {
  effectiveNodeId: Ref<number>
  isEffectiveRemoteNode: Ref<boolean>
  refreshNodesNow: () => Promise<any>
}

export function useRoutingRules({
  effectiveNodeId,
  isEffectiveRemoteNode,
  refreshNodesNow,
}: UseRoutingRulesOptions) {
  const routingConfig = ref<RoutingConfig>({
    domainStrategy: 'IPIfNonMatch',
    rules: [],
  })

  const inboundsList = shallowRef<any[]>([])
  const outboundsList = shallowRef<any[]>([])
  const dependenciesLoaded = ref(false)
  const loadError = ref('')
  const saving = ref(false)

  const showRuleDrawer = ref(false)
  const isEditingRule = ref(false)
  const editingIndex = ref(-1)
  const ruleForm = ref<RuleFormData>(createEmptyRuleForm())

  const showPresetModal = ref(false)
  const presetData = ref<RoutingPresetData>({
    type: '',
    title: '',
    description: '',
    selectedOutbound: 'block',
    rules: [],
  })

  let fetchDepSeq = 0
  let isUnmounted = false

  const availableOutboundTags = computed(() => {
    const tags = outboundsList.value.map((o) => o.tag).filter((t) => t)
    if (!tags.includes('direct')) tags.unshift('direct')
    if (!tags.includes('block')) tags.push('block')
    return tags
  })

  const availableInboundTags = computed(() => inboundsList.value.map((i) => i.tag).filter((t) => t))

  const isKnownOutbound = (tag: string) =>
    availableOutboundTags.value.includes(tag) || tag === 'api'

  const fetchAllDependencies = async () => {
    const seq = ++fetchDepSeq
    dependenciesLoaded.value = false
    loadError.value = ''
    const nodeId = effectiveNodeId.value
    try {
      const [routeRes, inbRes, outRes] = await Promise.all([
        getRouting(nodeId),
        getInbounds(nodeId),
        getOutbounds(nodeId),
      ])
      if (isUnmounted || seq !== fetchDepSeq) return
      routingConfig.value = {
        domainStrategy: routeRes?.domainStrategy || 'IPIfNonMatch',
        ...(routeRes?.domainMatcher ? { domainMatcher: routeRes.domainMatcher } : {}),
        rules: Array.isArray(routeRes?.rules) ? routeRes.rules : [],
        ...(Array.isArray(routeRes?.balancers) ? { balancers: routeRes.balancers } : {}),
      }
      inboundsList.value = Array.isArray(inbRes) ? inbRes : []
      outboundsList.value = Array.isArray(outRes) ? outRes : []
      dependenciesLoaded.value = true
      loadError.value = ''
    } catch (err) {
      if (!isUnmounted && seq === fetchDepSeq) {
        const msg = getErrorMessage(err)
        loadError.value = msg
        console.error(err)
        toast.error('加载路由分流配置失败：' + msg)
      }
    }
  }

  const openAddRuleDrawer = () => {
    isEditingRule.value = false
    editingIndex.value = -1
    const defaultOutbound = availableOutboundTags.value.includes('block')
      ? 'block'
      : availableOutboundTags.value[0] || 'direct'
    ruleForm.value = createEmptyRuleForm(defaultOutbound)
    showRuleDrawer.value = true
  }

  const editRule = (idx: number) => {
    isEditingRule.value = true
    editingIndex.value = idx
    const r = routingConfig.value.rules[idx]
    const isCustom = Boolean(r.outboundTag && !availableOutboundTags.value.includes(r.outboundTag))

    ruleForm.value = {
      tag: r.tag || '',
      targetType: r.balancerTag ? 'balancer' : 'outbound',
      outboundTag: isCustom
        ? '__custom__'
        : r.outboundTag || availableOutboundTags.value[0] || 'direct',
      customOutboundTag: isCustom ? r.outboundTag || '' : '',
      balancerTag: r.balancerTag || '',
      domainMatcher: r.domainMatcher || '',
      selectedInboundTag: '',
      inboundTagsStr: (r.inboundTag || []).join(', '),
      vlessRoute: r.vlessRoute || '',
      userStr: (r.user || []).join(', '),
      domainStr: (r.domain || []).join(',\n'),
      ipStr: (r.ip || []).join(',\n'),
      sourceStr: (r.source || []).join(',\n'),
      sourcePort: r.sourcePort || '',
      port: r.port || '',
      network: r.network || '',
      protocolStr: (r.protocol || []).join(', '),
    }
    showRuleDrawer.value = true
  }

  const saveRuleInDrawer = (submitted?: RuleFormData) => {
    if (submitted) {
      ruleForm.value = { ...submitted }
    }
    const newRule: RoutingRule = { type: 'field' }
    if (ruleForm.value.targetType === 'balancer') {
      const balancer = ruleForm.value.balancerTag.trim()
      if (!balancer) {
        toast.error('请填写负载均衡组标识 (BalancerTag)')
        return
      }
      newRule.balancerTag = balancer
    } else {
      let targetOutbound = ruleForm.value.outboundTag
      if (targetOutbound === '__custom__') {
        targetOutbound = ruleForm.value.customOutboundTag.trim()
      }
      if (!targetOutbound) {
        toast.error('请选择或输入目标出站 (OutboundTag)')
        return
      }
      newRule.outboundTag = targetOutbound
    }

    if (ruleForm.value.tag.trim()) newRule.tag = ruleForm.value.tag.trim()
    if (ruleForm.value.domainMatcher.trim())
      newRule.domainMatcher = ruleForm.value.domainMatcher.trim()
    if (ruleForm.value.vlessRoute.trim()) newRule.vlessRoute = ruleForm.value.vlessRoute.trim()

    const users = parseRuleArray(ruleForm.value.userStr)
    if (users) newRule.user = users
    const inbounds = parseRuleArray(ruleForm.value.inboundTagsStr)
    if (inbounds) newRule.inboundTag = inbounds
    const domains = parseRuleArray(ruleForm.value.domainStr)
    if (domains) newRule.domain = domains
    const ips = parseRuleArray(ruleForm.value.ipStr)
    if (ips) newRule.ip = ips
    const sources = parseRuleArray(ruleForm.value.sourceStr)
    if (sources) newRule.source = sources
    if (ruleForm.value.sourcePort.trim()) newRule.sourcePort = ruleForm.value.sourcePort.trim()
    if (ruleForm.value.port.trim()) newRule.port = ruleForm.value.port.trim()
    if (ruleForm.value.network.trim()) newRule.network = ruleForm.value.network.trim()
    const protos = parseRuleArray(ruleForm.value.protocolStr)
    if (protos) newRule.protocol = protos

    const hasMatchCondition =
      Boolean(newRule.domain?.length) ||
      Boolean(newRule.ip?.length) ||
      Boolean(newRule.port) ||
      Boolean(newRule.source?.length) ||
      Boolean(newRule.sourcePort) ||
      Boolean(newRule.network) ||
      Boolean(newRule.protocol?.length) ||
      Boolean(newRule.inboundTag?.length) ||
      Boolean(newRule.user?.length) ||
      Boolean(newRule.vlessRoute)

    if (!hasMatchCondition) {
      toast.error(
        '请至少配置一项匹配条件 (域名/IP/源IP/源端口/目的端口/网络/协议/入站/用户/VLESS路由)'
      )
      return
    }

    if (!Array.isArray(routingConfig.value.rules)) routingConfig.value.rules = []
    if (isEditingRule.value && editingIndex.value >= 0) {
      routingConfig.value.rules[editingIndex.value] = newRule
    } else {
      routingConfig.value.rules.push(newRule)
    }
    showRuleDrawer.value = false
  }

  const deleteRule = (idx: number) => {
    if (!Array.isArray(routingConfig.value.rules)) return
    routingConfig.value.rules.splice(idx, 1)
  }

  const openPresetWizard = (type: RoutingPresetType) => {
    presetData.value = buildPresetData(type, availableOutboundTags.value)
    showPresetModal.value = true
  }

  const confirmInjectPreset = () => {
    if (!Array.isArray(routingConfig.value.rules)) routingConfig.value.rules = []
    for (const r of presetData.value.rules) {
      routingConfig.value.rules.push({
        ...r,
        outboundTag: presetData.value.selectedOutbound,
      })
    }
    showPresetModal.value = false
  }

  const saveAllRouting = async () => {
    if (!dependenciesLoaded.value) {
      toast.error('路由配置尚未加载完成，请先刷新重试')
      return
    }
    if (isEffectiveRemoteNode.value) {
      const rules = Array.isArray(routingConfig.value.rules) ? routingConfig.value.rules : []
      const unknownTags = Array.from(
        new Set(
          rules
            .filter(
              (r) =>
                !r.balancerTag && typeof r.outboundTag === 'string' && r.outboundTag.trim() !== ''
            )
            .map((r) => r.outboundTag!.trim())
            .filter((tag) => !isKnownOutbound(tag))
        )
      )
      if (unknownTags.length > 0) {
        const confirmed = await confirmDialog({
          title: '检测到未定义的出站 Tag',
          message: `检测到以下规则引用了当前节点尚不存在的出站 Tag：${unknownTags.join(', ')}\n继续保存可能导致 Agent xray -test 校验失败，确认继续保存吗？`,
          confirmText: '继续保存',
          variant: 'warning',
        })
        if (!confirmed) return
      }
    }
    saving.value = true
    try {
      await saveRouting(routingConfig.value, effectiveNodeId.value)
      toast.success(
        isEffectiveRemoteNode.value ? '远端节点路由分流配置已保存' : '路由分流配置已保存并生效'
      )
      await fetchAllDependencies()
      if (isEffectiveRemoteNode.value) {
        void refreshNodesNow()
      }
    } catch (err) {
      toast.error('保存失败：' + getErrorMessage(err))
    } finally {
      saving.value = false
    }
  }

  onUnmounted(() => {
    isUnmounted = true
    fetchDepSeq += 1
  })

  return {
    routingConfig,
    dependenciesLoaded,
    loadError,
    saving,
    availableOutboundTags,
    availableInboundTags,
    isKnownOutbound,
    showRuleDrawer,
    isEditingRule,
    editingIndex,
    ruleForm,
    showPresetModal,
    presetData,
    fetchAllDependencies,
    openAddRuleDrawer,
    editRule,
    saveRuleInDrawer,
    deleteRule,
    openPresetWizard,
    confirmInjectPreset,
    saveAllRouting,
  }
}
