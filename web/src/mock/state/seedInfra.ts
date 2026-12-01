const j = (v: unknown) => JSON.stringify(v)

const DEMO_REALITY_PRIV = 'OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc'
const DEMO_REALITY_PUB = 'FMdWD0uS9lrXUAoMmTP5e2LLD-mk8vO8JTZmAE9vdww'
const DEMO_SNIFFING = j({ enabled: true, destOverride: ['http', 'tls'], routeOnly: false })

const makeSocksInbound = (
  id: number,
  tag: string,
  port: number,
  upBytes: number,
  downBytes: number
) => ({
  id,
  tag,
  listen: '127.0.0.1',
  port,
  externalPort: port,
  externalHost: '',
  routeId: 0,
  protocol: 'socks',
  settingsJson: j({ auth: 'noauth', udp: true }),
  streamSettings: '{}',
  sniffingJson: DEMO_SNIFFING,
  subRoutesJson: '[]',
  boundUserEmail: '',
  upBytes,
  downBytes,
  enabled: true,
  isAlive: true,
  latencyMs: 1,
})

const makeVlessOutbound = (
  id: number,
  tag: string,
  address: string,
  uuid: string,
  stream: Record<string, unknown>
) => ({
  id,
  tag,
  protocol: 'vless',
  settingsJson: j({ vnext: [{ address, port: 443, users: [{ id: uuid, encryption: 'none' }] }] }),
  streamSettings: j(stream),
})

export const SEED_INBOUNDS = [
  {
    id: 1,
    tag: 'vless-reality',
    listen: '0.0.0.0',
    port: 4434,
    externalPort: 443,
    externalHost: 'demo.example.com',
    routeId: 0,
    sortOrder: 0,
    protocol: 'vless',
    settingsJson: j({ decryption: 'none', clients: [] }),
    streamSettings: j({
      network: 'tcp',
      security: 'reality',
      realitySettings: {
        dest: 'www.example.com:443',
        serverNames: ['www.example.com'],
        privateKey: DEMO_REALITY_PRIV,
        publicKey: DEMO_REALITY_PUB,
        shortIds: ['0123456789abcdef'],
      },
    }),
    sniffingJson: j({ enabled: true, destOverride: ['http', 'tls', 'quic'], routeOnly: true }),
    subRoutesJson: j([
      {
        routeId: 1,
        sortOrder: 1,
        name: '🇯🇵 日本东京原生 (直连出口)',
        outboundTag: 'direct',
        enabled: true,
      },
      {
        routeId: 2,
        sortOrder: 2,
        name: '🇭🇰 香港低延迟 (落地节点)',
        outboundTag: 'hk-landing',
        enabled: true,
      },
      {
        routeId: 3,
        sortOrder: 3,
        name: '🇺🇸 美国西海岸 (WARP 解锁)',
        outboundTag: 'warp-out',
        enabled: true,
      },
    ]),
    boundUserEmail: '',
    upBytes: 3221225472,
    downBytes: 8589934592,
    enabled: true,
    subExposed: true,
    isAlive: true,
    latencyMs: 18,
  },
  {
    id: 2,
    tag: 'vmess-ws',
    listen: '0.0.0.0',
    port: 8080,
    externalPort: 80,
    externalHost: 'demo.example.com',
    routeId: 0,
    protocol: 'vmess',
    settingsJson: j({ clients: [] }),
    streamSettings: j({
      network: 'ws',
      security: 'none',
      wsSettings: { path: '/vmess', headers: { Host: 'demo.example.com' } },
    }),
    sniffingJson: DEMO_SNIFFING,
    subRoutesJson: '[]',
    boundUserEmail: '',
    upBytes: 1073741824,
    downBytes: 2147483648,
    enabled: true,
    subExposed: true,
    isAlive: true,
    latencyMs: 24,
  },
  {
    id: 3,
    tag: 'trojan-reality',
    listen: '0.0.0.0',
    port: 8443,
    externalPort: 8443,
    externalHost: 'demo.example.com',
    routeId: 0,
    protocol: 'trojan',
    settingsJson: j({ clients: [] }),
    streamSettings: j({
      network: 'tcp',
      security: 'reality',
      realitySettings: {
        dest: 'gateway.icloud.com:443',
        serverNames: ['gateway.icloud.com'],
        privateKey: DEMO_REALITY_PRIV,
        publicKey: DEMO_REALITY_PUB,
        shortIds: ['0123456789abcdef'],
      },
    }),
    sniffingJson: DEMO_SNIFFING,
    subRoutesJson: '[]',
    boundUserEmail: '',
    upBytes: 536870912,
    downBytes: 1073741824,
    enabled: true,
    subExposed: true,
    isAlive: true,
    latencyMs: 21,
  },
  {
    id: 4,
    tag: 'ss-in',
    listen: '0.0.0.0',
    port: 8388,
    externalPort: 8388,
    externalHost: 'demo.example.com',
    routeId: 0,
    protocol: 'shadowsocks',
    settingsJson: j({
      method: '2022-blake3-aes-128-gcm',
      password: 'xray-panel-demo-password-2026',
      network: 'tcp,udp',
    }),
    streamSettings: '{}',
    sniffingJson: DEMO_SNIFFING,
    subRoutesJson: '[]',
    boundUserEmail: '',
    upBytes: 268435456,
    downBytes: 536870912,
    enabled: true,
    subExposed: true,
    isAlive: true,
    latencyMs: 19,
  },
  makeSocksInbound(5, 'local', 10808, 134217728, 536870912),
  makeSocksInbound(6, 'local-other', 10809, 33554432, 67108864),
]

export const SEED_OUTBOUNDS = [
  {
    id: 1,
    tag: 'direct',
    protocol: 'freedom',
    settingsJson: '{}',
    streamSettings: j({ sockopt: { domainStrategy: 'UseIPv4' } }),
  },
  {
    id: 2,
    tag: 'block',
    protocol: 'blackhole',
    settingsJson: j({ response: { type: 'none' } }),
    streamSettings: '{}',
  },
  {
    id: 3,
    tag: 'warp-out',
    protocol: 'wireguard',
    settingsJson: j({
      address: ['172.16.0.2/32'],
      mtu: 1280,
      noKernelTun: true,
      peers: [
        {
          endpoint: 'engage.cloudflareclient.com:2408',
          publicKey: 'DEMO_WARP_PEER_PUBLIC_KEY_PLACEHOLDER_00000=',
        },
      ],
      secretKey: 'DEMO_WARP_SECRET_KEY_PLACEHOLDER_0000000000=',
    }),
    streamSettings: '{}',
  },
  makeVlessOutbound(
    4,
    'hk-landing',
    'hk-node.example.com',
    'a1a030bb-9b90-4d07-b54c-52a412598b66',
    {
      network: 'xhttp',
      security: 'reality',
      realitySettings: {
        serverName: 'speed.cloudflare.com',
        publicKey: 'vI3J4JxuMsq2oIqmxbkptvR0HDYnveA0STiNbh7TpGo',
        fingerprint: 'chrome',
      },
      xhttpSettings: { path: '/show_imglikeyou', mode: 'stream-one' },
    }
  ),
  makeVlessOutbound(
    5,
    'jp-landing',
    'jp-node.example.com',
    'b2b040cc-8c80-4e08-a55d-63b523609c77',
    {
      network: 'tcp',
      security: 'reality',
      realitySettings: {
        serverName: 'gateway.icloud.com',
        publicKey: DEMO_REALITY_PUB,
        fingerprint: 'chrome',
      },
    }
  ),
]

export const SEED_ROUTING = {
  domainStrategy: 'IPIfNonMatch',
  rules: [
    { type: 'field', outboundTag: 'block', ip: ['geoip:private'] },
    { type: 'field', outboundTag: 'block', protocol: ['bittorrent'] },
    { type: 'field', outboundTag: 'block', port: '25', network: 'tcp' },
    { type: 'field', outboundTag: 'warp-out', domain: ['geosite:category-ads-all', 'geosite:cn'] },
    { type: 'field', outboundTag: 'warp-out', ip: ['geoip:cn'] },
    {
      type: 'field',
      outboundTag: 'hk-landing',
      inboundTag: ['trojan-reality'],
      domain: ['geosite:netflix', 'geosite:disney'],
    },
  ],
}

export const SEED_DNS = {
  servers: ['https+local://1.1.1.1/dns-query', '8.8.8.8', 'localhost'],
  queryStrategy: 'UseIPv4',
}
