const BASE_UTLS_FINGERPRINTS = [
  'chrome',
  'firefox',
  'safari',
  'ios',
  'android',
  'edge',
  '360',
  'qq',
  'random',
  'randomized',
] as const

export const UTLS_FINGERPRINT_OPTIONS = BASE_UTLS_FINGERPRINTS.map((fp) => ({
  label: fp === 'chrome' ? 'chrome (推荐)' : fp,
  value: fp,
}))

export const CLIENT_FINGERPRINT_OPTIONS = [
  { label: '跟随系统默认设置 (推荐)', value: '' },
  ...BASE_UTLS_FINGERPRINTS.map((fp) => ({ label: fp, value: fp })),
]

export const RELAY_SUPPORTED_PROTOCOLS = ['vless', 'vmess', 'trojan', 'shadowsocks'] as const

export const DOMAIN_STRATEGY_OPTIONS = [
  { value: 'UseIP', label: 'UseIP (双栈自动解析)' },
  { value: 'UseIPv4', label: 'UseIPv4 (仅 IPv4 - 推荐)', shortLabel: 'UseIPv4 (仅 IPv4)' },
  { value: 'UseIPv6', label: 'UseIPv6 (仅 IPv6)' },
  { value: 'UseIPv4v6', label: 'UseIPv4v6 (PreferIPv4 - 优先IPv4回退IPv6)' },
  { value: 'UseIPv6v4', label: 'UseIPv6v4 (PreferIPv6 - 优先IPv6回退IPv4)' },
  { value: 'ForceIP', label: 'ForceIP (强制内置DNS双栈解析)' },
  { value: 'ForceIPv4', label: 'ForceIPv4 (强制仅 IPv4)' },
  { value: 'ForceIPv6', label: 'ForceIPv6 (强制仅 IPv6)' },
  { value: 'ForceIPv4v6', label: 'ForceIPv4v6 (强制优先IPv4回退IPv6)' },
  { value: 'ForceIPv6v4', label: 'ForceIPv6v4 (强制优先IPv6回退IPv4)' },
] as const

export const DUAL_STACK_FALLBACK_STRATEGIES = [
  'UseIPv4v6',
  'UseIPv6v4',
  'ForceIPv4v6',
  'ForceIPv6v4',
] as const
