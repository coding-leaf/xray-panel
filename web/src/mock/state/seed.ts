import {
  SEED_AUDIT_LOGS,
  SEED_GEODATA,
  SEED_LOGS,
  SEED_SETTINGS,
  SEED_SNAPSHOTS,
  SEED_USERS,
} from './seedEntities'
import { SEED_DNS, SEED_INBOUNDS, SEED_OUTBOUNDS, SEED_ROUTING } from './seedInfra'
import { SEED_NODES } from './seedNodes'
import type { MockState } from './types'

export const DEFAULT_RAW_STATE: MockState = {
  inbounds: SEED_INBOUNDS,
  outbounds: SEED_OUTBOUNDS,
  routing: SEED_ROUTING,
  dns: SEED_DNS,
  users: SEED_USERS,
  nodes: SEED_NODES,
  logs: SEED_LOGS,
  settings: SEED_SETTINGS,
  snapshots: SEED_SNAPSHOTS,
  geodata: SEED_GEODATA,
  auditLogs: SEED_AUDIT_LOGS,
}
