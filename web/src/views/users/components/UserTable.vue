<template>
  <div class="space-y-4">
    <!-- Top Action & Header -->
    <div
      class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">用户与多节点归属管理</h1>
          <Badge variant="outline" class="text-[10px]">
            {{ filteredUsers.length }} / {{ users.length }} 位用户
          </Badge>
          <Badge variant="success" :dot="true" class="text-[10px] hidden sm:inline-flex">
            gRPC 毫秒内存热生效
          </Badge>
        </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          支持批量延期与流量重置、独立安全订阅 Token、每月周期自动重置与并发设备限制
        </p>
      </div>

      <div class="flex items-center gap-2">
        <Button variant="default" size="sm" @click="emit('add')">
          <Plus class="w-3.5 h-3.5 mr-1" />
          <span>添加用户</span>
        </Button>
      </div>
    </div>

    <!-- Quick Stats Cards (KPI Metrics) -->
    <div class="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
      <div class="rounded-lg border border-border bg-card p-3 space-y-1">
        <div class="flex items-center justify-between text-muted-foreground text-[11px]">
          <span>总用户数</span>
          <Users class="w-3.5 h-3.5" />
        </div>
        <div class="text-base font-bold font-mono text-foreground">
          {{ users.length }}
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-3 space-y-1">
        <div class="flex items-center justify-between text-muted-foreground text-[11px]">
          <span>在线传输</span>
          <Activity class="w-3.5 h-3.5 text-emerald-400" />
        </div>
        <div class="text-base font-bold font-mono text-emerald-400">
          {{ onlineUsersCount }}
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-3 space-y-1">
        <div class="flex items-center justify-between text-muted-foreground text-[11px]">
          <span>正常启用</span>
          <Check class="w-3.5 h-3.5 text-foreground" />
        </div>
        <div class="text-base font-bold font-mono text-foreground">
          {{ enabledUsersCount }}
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-3 space-y-1">
        <div class="flex items-center justify-between text-muted-foreground text-[11px]">
          <span>临期/超额/停用</span>
          <AlertCircle class="w-3.5 h-3.5 text-amber-400" />
        </div>
        <div class="text-base font-bold font-mono text-amber-400">
          {{ attentionUsersCount }}
        </div>
      </div>
    </div>

    <!-- Filter & Search Bar -->
    <div class="flex flex-col sm:flex-row items-stretch sm:items-center justify-between gap-2.5">
      <div class="flex flex-1 items-center gap-2 max-w-lg">
        <div class="relative w-full">
          <Search class="absolute left-2.5 top-2.5 w-3.5 h-3.5 text-muted-foreground" />
          <input
            :value="searchQuery"
            @input="onSearchInput"
            type="text"
            placeholder="搜索用户名 / 邮箱 / 备注 / UUID / Token / 节点..."
            class="w-full bg-neutral-950 border border-border text-foreground text-xs rounded-md pl-8 pr-3 h-8 placeholder:text-muted-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>

        <select
          :value="statusFilter"
          @change="onStatusFilterChange"
          class="h-8 bg-neutral-950 border border-border text-foreground text-xs rounded-md px-2.5 font-mono focus:outline-none focus:ring-1 focus:ring-ring shrink-0"
        >
          <option value="all">全部状态</option>
          <option value="online">在线传输</option>
          <option value="enabled">已启用</option>
          <option value="disabled">已停用</option>
          <option value="expired">已到期</option>
          <option value="overquota">已超额</option>
        </select>
      </div>

      <div class="flex items-center justify-between sm:justify-end gap-2 text-xs">
        <label
          v-if="!isDesktop && filteredUsers.length > 0"
          class="flex items-center gap-1.5 text-muted-foreground cursor-pointer text-xs"
        >
          <input
            type="checkbox"
            :checked="isAllUsersSelected"
            @change="emit('toggle-select-all')"
            class="rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer"
          />
          <span>全选</span>
        </label>
        <span v-if="selectedUserIds.length > 0" class="text-muted-foreground font-mono"
          >已选 {{ selectedUserIds.length }} 位</span
        >
      </div>
    </div>

    <!-- Batch Action Floating Bar -->
    <div
      v-if="selectedUserIds.length > 0"
      class="rounded-lg border border-border bg-card p-3 flex flex-wrap items-center justify-between gap-3 shadow-sm transition-all"
    >
      <div class="flex items-center gap-2 text-xs">
        <Badge variant="default" class="font-mono">
          已勾选 {{ selectedUserIds.length }} 位用户
        </Badge>
        <span class="text-muted-foreground hidden sm:inline">批量执行运维指令：</span>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <Button
          variant="secondary"
          size="sm"
          @click="emit('batch-renew', 30)"
          class="text-xs font-mono"
        >
          <CalendarPlus class="w-3.5 h-3.5 mr-1 text-emerald-400" />
          <span>+30天</span>
        </Button>
        <Button
          variant="secondary"
          size="sm"
          @click="emit('batch-renew', 90)"
          class="text-xs font-mono"
        >
          <CalendarPlus class="w-3.5 h-3.5 mr-1 text-emerald-400" />
          <span>+90天</span>
        </Button>
        <Button
          variant="secondary"
          size="sm"
          @click="emit('batch-renew', 365)"
          class="text-xs font-mono"
        >
          <CalendarPlus class="w-3.5 h-3.5 mr-1 text-emerald-400" />
          <span>+365天</span>
        </Button>
        <Button
          variant="secondary"
          size="sm"
          @click="emit('batch-reset-traffic')"
          class="text-xs font-mono"
        >
          <RotateCcw class="w-3.5 h-3.5 mr-1 text-cyan-400" />
          <span>重置流量</span>
        </Button>
        <Button
          variant="secondary"
          size="sm"
          @click="emit('batch-set-status', true)"
          class="text-xs font-mono"
        >
          启用
        </Button>
        <Button
          variant="secondary"
          size="sm"
          @click="emit('batch-set-status', false)"
          class="text-xs font-mono"
        >
          停用
        </Button>
        <Button
          variant="destructive"
          size="sm"
          @click="emit('batch-delete')"
          class="text-xs font-mono"
        >
          <Trash2 class="w-3.5 h-3.5 mr-1" />
          <span>批量删除</span>
        </Button>
        <Button
          variant="ghost"
          size="sm"
          @click="emit('clear-selection')"
          class="text-xs text-muted-foreground hover:text-foreground"
        >
          取消
        </Button>
      </div>
    </div>

    <!-- Main Table View (Desktop) -->
    <div v-if="isDesktop">
      <Table>
        <TableHeader>
          <TableRow class="hover:bg-transparent cursor-default">
            <TableHead class="w-10 text-center">
              <input
                type="checkbox"
                :checked="isAllUsersSelected"
                @change="emit('toggle-select-all')"
                class="rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer"
              />
            </TableHead>
            <TableHead class="min-w-[180px]">用户名 / 标识</TableHead>
            <TableHead class="min-w-[140px]">授权入站节点</TableHead>
            <TableHead class="min-w-[160px]">流量配额</TableHead>
            <TableHead class="min-w-[130px]">有效期与重置</TableHead>
            <TableHead class="min-w-[120px]">状态与实时速率</TableHead>
            <TableHead class="text-right min-w-[170px]">操作</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow
            v-for="row in userDisplayRows"
            :key="row.user.id"
            @click="emit('inspect', row.user)"
            :class="{ 'bg-muted/30': currentInspectorUserId === row.user.id }"
          >
            <!-- Checkbox -->
            <TableCell class="text-center" @click.stop>
              <input
                type="checkbox"
                :checked="selectedIdSet.has(row.user.id)"
                @change="onUserCheck(row.user.id)"
                class="rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer"
              />
            </TableCell>

            <!-- Username & Email & SubToken & Remark & Flow -->
            <TableCell>
              <div class="flex items-center gap-1.5 max-w-[220px]">
                <span
                  class="font-mono font-medium text-foreground text-xs truncate"
                  :title="row.user.email"
                  >{{ row.user.email }}</span
                >
                <Badge
                  v-if="row.user.flow === 'xtls-rprx-vision'"
                  variant="outline"
                  class="text-[9px] px-1 py-0 text-cyan-400 border-cyan-500/30 font-mono shrink-0"
                  >Vision</Badge
                >
                <Badge
                  v-else-if="row.user.flow === 'none'"
                  variant="outline"
                  class="text-[9px] px-1 py-0 text-neutral-400 border-neutral-700 font-mono shrink-0"
                  >无流控</Badge
                >
                <Badge
                  v-else-if="row.user.flow"
                  variant="outline"
                  class="text-[9px] px-1 py-0 font-mono shrink-0"
                  >{{ row.user.flow }}</Badge
                >
              </div>
              <div
                v-if="row.user.remark"
                class="text-[10px] text-neutral-300 truncate max-w-[220px] mt-0.5"
                :title="row.user.remark"
              >
                {{ row.user.remark }}
              </div>
              <div
                class="text-[10px] text-muted-foreground font-mono flex items-center gap-1.5 mt-0.5"
              >
                <span v-if="row.user.ipLimit > 0" class="text-amber-400 font-semibold"
                  >限 {{ row.user.ipLimit }} IP</span
                >
                <span v-else>无IP限制</span>
                <span>•</span>
                <span class="truncate max-w-[120px]" :title="row.user.subToken || '未生成'">
                  Token:
                  {{ row.user.subToken ? row.user.subToken.substring(0, 8) + '...' : '未生成' }}
                </span>
              </div>
            </TableCell>

            <!-- Inbound Tags -->
            <TableCell>
              <div class="flex flex-wrap gap-1 max-w-[200px]">
                <Badge
                  v-for="tagItem in row.visibleTags"
                  :key="tagItem.tag"
                  variant="outline"
                  class="text-[10px] px-1.5 py-0 font-mono"
                >
                  <span>{{ tagItem.tag }}</span>
                  <span v-if="tagItem.routesCount" class="text-cyan-400 font-bold ml-0.5"
                    >({{ tagItem.routesCount }}线)</span
                  >
                </Badge>
                <Badge
                  v-if="row.hiddenCount > 0"
                  variant="secondary"
                  class="text-[10px] px-1 py-0 font-mono"
                  :title="row.hiddenTitle"
                >
                  +{{ row.hiddenCount }}
                </Badge>
                <span v-if="!row.totalTagCount" class="text-[11px] text-muted-foreground font-mono">
                  未分配节点
                </span>
              </div>
            </TableCell>

            <!-- Traffic Usage & Progress -->
            <TableCell class="font-mono">
              <div class="space-y-1">
                <div class="text-xs text-foreground flex items-center justify-between">
                  <span>{{ formatBytes(row.user.upBytes + row.user.downBytes) }}</span>
                  <span class="text-muted-foreground text-[11px]"
                    >/
                    {{
                      row.user.totalBytes > 0 ? formatBytes(row.user.totalBytes) : '无限制'
                    }}</span
                  >
                </div>
                <div
                  v-if="row.user.totalBytes > 0"
                  class="w-full max-w-[140px] h-1.5 bg-neutral-900 rounded-full overflow-hidden border border-border/40"
                >
                  <div
                    class="h-full rounded-full transition-all"
                    :class="getTrafficProgressClass(row.user)"
                    :style="{ width: `${Math.min(100, getTrafficPercent(row.user))}%` }"
                  />
                </div>
              </div>
            </TableCell>

            <!-- Expire Date & Reset -->
            <TableCell class="font-mono text-[11px]">
              <div
                :class="
                  isUserExpired(row.user) ? 'text-amber-400 font-semibold' : 'text-foreground'
                "
              >
                {{ row.user.expireTime > 0 ? formatDate(row.user.expireTime) : '永久有效' }}
                <span v-if="isUserExpired(row.user)" class="text-[10px] text-rose-400 ml-1"
                  >(已到期)</span
                >
              </div>
              <div v-if="row.user.resetDay > 0" class="text-[10px] text-cyan-400/90 mt-0.5">
                每月 {{ row.user.resetDay }} 日自动重置
              </div>
            </TableCell>

            <!-- Status & Live Speeds -->
            <TableCell>
              <div class="space-y-1">
                <div class="flex items-center gap-1.5">
                  <Badge :variant="getUserBadgeVariant(row.user)" :dot="true" class="text-[10px]">
                    {{ getUserStatusText(row.user) }}
                  </Badge>
                </div>
                <!-- Real-time transfer speed -->
                <div
                  v-if="
                    getUserSpeed(row.user).isOnline &&
                    (getUserSpeed(row.user).upSpeed > 0 || getUserSpeed(row.user).downSpeed > 0)
                  "
                  class="text-[10px] font-mono text-cyan-400 flex items-center gap-1"
                >
                  <span>↑{{ formatBytes(getUserSpeed(row.user).upSpeed) }}/s</span>
                  <span>↓{{ formatBytes(getUserSpeed(row.user).downSpeed) }}/s</span>
                </div>
              </div>
            </TableCell>

            <!-- Quick Action Buttons -->
            <TableCell class="text-right" @click.stop>
              <div class="flex items-center justify-end gap-1">
                <Button
                  variant="ghost"
                  size="icon"
                  @click="emit('inspect', row.user)"
                  title="打开巡检抽屉"
                >
                  <SlidersHorizontal class="w-3.5 h-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  @click="copyText(UserSubscriptionService.getDirectTokenSubUrl(row.user))"
                  title="复制聚合订阅链接"
                >
                  <Copy class="w-3.5 h-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  @click="emit('share', row.user)"
                  title="二维码与安全提取码"
                >
                  <QrCode class="w-3.5 h-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  @click="emit('history', row.user)"
                  title="查看流量历史趋势"
                >
                  <BarChart2 class="w-3.5 h-3.5 text-cyan-400" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  @click="emit('edit', row.user)"
                  title="编辑用户配置"
                >
                  <Edit class="w-3.5 h-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  class="text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
                  @click="emit('delete', row.user.id)"
                  title="删除用户"
                >
                  <Trash2 class="w-3.5 h-3.5" />
                </Button>
              </div>
            </TableCell>
          </TableRow>

          <!-- Empty State -->
          <TableRow v-if="!filteredUsers.length" class="hover:bg-transparent">
            <TableCell colspan="7" class="p-10 text-center text-muted-foreground">
              <div class="flex flex-col items-center justify-center gap-2">
                <Users class="w-8 h-8 text-neutral-600 mb-1" />
                <p class="text-xs font-medium text-neutral-300">没有匹配的用户记录</p>
                <p class="text-[11px] text-muted-foreground">
                  可尝试调整搜索关键字或筛选条件，或点击右上角添加新用户
                </p>
              </div>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </div>

    <!-- Mobile Card Stream View (< md) -->
    <div v-else class="space-y-2.5">
      <div
        v-for="row in userDisplayRows"
        :key="row.user.id"
        @click="emit('inspect', row.user)"
        class="rounded-lg border bg-neutral-950 p-3 space-y-2.5 transition-all cursor-pointer"
        :class="[
          selectedIdSet.has(row.user.id)
            ? 'border-indigo-500/70 bg-indigo-500/5'
            : currentInspectorUserId === row.user.id
              ? 'border-border bg-muted/20'
              : 'border-border hover:border-border/80',
        ]"
      >
        <!-- Card Top Bar: Checkbox + Email + Status & Speed -->
        <div class="flex items-start justify-between gap-2 pb-2 border-b border-border/50">
          <div class="flex items-start gap-2 min-w-0 flex-1">
            <input
              type="checkbox"
              :checked="selectedIdSet.has(row.user.id)"
              @click.stop
              @change="onUserCheck(row.user.id)"
              class="mt-0.5 rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer shrink-0"
            />
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-1.5">
                <span
                  class="font-mono font-medium text-foreground text-xs truncate"
                  :title="row.user.email"
                >
                  {{ row.user.email }}
                </span>
                <Badge
                  v-if="row.user.flow === 'xtls-rprx-vision'"
                  variant="outline"
                  class="text-[9px] px-1 py-0 text-cyan-400 border-cyan-500/30 font-mono shrink-0"
                  >Vision</Badge
                >
                <Badge
                  v-else-if="row.user.flow === 'none'"
                  variant="outline"
                  class="text-[9px] px-1 py-0 text-neutral-400 border-neutral-700 font-mono shrink-0"
                  >无流控</Badge
                >
                <Badge
                  v-else-if="row.user.flow"
                  variant="outline"
                  class="text-[9px] px-1 py-0 font-mono shrink-0"
                  >{{ row.user.flow }}</Badge
                >
              </div>
              <div
                v-if="row.user.remark"
                class="text-[10px] text-neutral-300 truncate mt-0.5"
                :title="row.user.remark"
              >
                {{ row.user.remark }}
              </div>
              <div
                class="text-[10px] text-muted-foreground font-mono flex items-center gap-1.5 mt-0.5"
              >
                <span v-if="row.user.ipLimit > 0" class="text-amber-400 font-semibold"
                  >限 {{ row.user.ipLimit }} IP</span
                >
                <span v-else>无IP限制</span>
                <span>•</span>
                <span class="truncate max-w-[100px]" :title="row.user.subToken || '未生成'">
                  Token:
                  {{ row.user.subToken ? row.user.subToken.substring(0, 8) + '...' : '未生成' }}
                </span>
              </div>
            </div>
          </div>

          <div class="flex flex-col items-end gap-1 shrink-0">
            <Badge :variant="getUserBadgeVariant(row.user)" :dot="true" class="text-[10px]">
              {{ getUserStatusText(row.user) }}
            </Badge>
            <div
              v-if="
                getUserSpeed(row.user).isOnline &&
                (getUserSpeed(row.user).upSpeed > 0 || getUserSpeed(row.user).downSpeed > 0)
              "
              class="text-[10px] font-mono text-cyan-400 flex items-center gap-1"
            >
              <span>↑{{ formatBytes(getUserSpeed(row.user).upSpeed) }}/s</span>
              <span>↓{{ formatBytes(getUserSpeed(row.user).downSpeed) }}/s</span>
            </div>
          </div>
        </div>

        <!-- Authorized Nodes row -->
        <div class="flex items-center justify-between text-xs font-mono">
          <span class="text-muted-foreground text-[11px] shrink-0">授权节点:</span>
          <div class="flex flex-wrap justify-end gap-1 min-w-0">
            <Badge
              v-for="tagItem in row.visibleTags"
              :key="tagItem.tag"
              variant="outline"
              class="text-[10px] px-1.5 py-0 font-mono"
            >
              <span>{{ tagItem.tag }}</span>
              <span v-if="tagItem.routesCount" class="text-cyan-400 font-bold ml-0.5"
                >({{ tagItem.routesCount }}线)</span
              >
            </Badge>
            <Badge
              v-if="row.hiddenCount > 0"
              variant="secondary"
              class="text-[10px] px-1 py-0 font-mono"
              :title="row.hiddenTitle"
            >
              +{{ row.hiddenCount }}
            </Badge>
            <span v-if="!row.totalTagCount" class="text-[11px] text-muted-foreground font-mono">
              未分配节点
            </span>
          </div>
        </div>

        <!-- Traffic Usage row & Progress bar -->
        <div class="space-y-1 font-mono text-xs">
          <div class="flex items-center justify-between">
            <span class="text-muted-foreground text-[11px]">流量配额:</span>
            <div class="flex items-center gap-1">
              <span class="text-foreground">{{
                formatBytes(row.user.upBytes + row.user.downBytes)
              }}</span>
              <span class="text-muted-foreground text-[11px]"
                >/ {{ row.user.totalBytes > 0 ? formatBytes(row.user.totalBytes) : '无限制' }}</span
              >
            </div>
          </div>
          <div
            v-if="row.user.totalBytes > 0"
            class="w-full h-1.5 bg-neutral-900 rounded-full overflow-hidden border border-border/40"
          >
            <div
              class="h-full rounded-full transition-all"
              :class="getTrafficProgressClass(row.user)"
              :style="{ width: `${Math.min(100, getTrafficPercent(row.user))}%` }"
            />
          </div>
        </div>

        <!-- Expire Date & Reset -->
        <div class="flex items-center justify-between text-[11px] font-mono">
          <span class="text-muted-foreground">有效期:</span>
          <div class="text-right">
            <span
              :class="isUserExpired(row.user) ? 'text-amber-400 font-semibold' : 'text-foreground'"
            >
              {{ row.user.expireTime > 0 ? formatDate(row.user.expireTime) : '永久有效' }}
              <span v-if="isUserExpired(row.user)" class="text-[10px] text-rose-400 ml-1"
                >(已到期)</span
              >
            </span>
            <span v-if="row.user.resetDay > 0" class="text-[10px] text-cyan-400/90 ml-1.5">
              (每月{{ row.user.resetDay }}日重置)
            </span>
          </div>
        </div>

        <!-- Card Action Buttons -->
        <div
          class="pt-2 border-t border-border/40 flex flex-wrap items-center justify-between gap-1"
          @click.stop
        >
          <div class="flex items-center gap-1">
            <Button
              variant="outline"
              size="sm"
              class="h-7 px-2 text-[11px]"
              @click="emit('inspect', row.user)"
            >
              <SlidersHorizontal class="w-3 h-3 mr-1" />
              <span>详情</span>
            </Button>
            <Button
              variant="secondary"
              size="sm"
              class="h-7 px-2 text-[11px]"
              @click="emit('share', row.user)"
            >
              <QrCode class="w-3 h-3 mr-1" />
              <span>分享</span>
            </Button>
            <Button
              variant="ghost"
              size="icon"
              class="h-7 w-7 text-muted-foreground hover:text-foreground"
              @click="copyText(UserSubscriptionService.getDirectTokenSubUrl(row.user))"
              title="复制聚合订阅链接"
            >
              <Copy class="w-3.5 h-3.5" />
            </Button>
            <Button
              variant="ghost"
              size="icon"
              class="h-7 w-7 text-cyan-400 hover:text-cyan-300"
              @click="emit('history', row.user)"
              title="查看流量历史趋势"
            >
              <BarChart2 class="w-3.5 h-3.5" />
            </Button>
          </div>
          <div class="flex items-center gap-1">
            <Button
              variant="secondary"
              size="sm"
              class="h-7 px-2 text-[11px]"
              @click="emit('edit', row.user)"
            >
              <Edit class="w-3 h-3 mr-1" />
              <span>编辑</span>
            </Button>
            <Button
              variant="ghost"
              size="icon"
              class="h-7 w-7 text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
              @click="emit('delete', row.user.id)"
              title="删除用户"
            >
              <Trash2 class="w-3.5 h-3.5" />
            </Button>
          </div>
        </div>
      </div>

      <!-- Empty State for Mobile -->
      <div
        v-if="!filteredUsers.length"
        class="p-8 text-center rounded-lg border border-border bg-neutral-950 text-muted-foreground"
      >
        <Users class="w-8 h-8 text-neutral-600 mx-auto mb-1.5" />
        <p class="text-xs font-medium text-neutral-300">没有匹配的用户记录</p>
        <p class="text-[11px] text-muted-foreground mt-0.5">
          可尝试调整搜索关键字或筛选条件，或点击右上角添加新用户
        </p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  Plus,
  Search,
  Edit,
  Trash2,
  RotateCcw,
  Copy,
  BarChart2,
  CalendarPlus,
  QrCode,
  SlidersHorizontal,
  Users,
  Activity,
  Check,
  AlertCircle,
} from 'lucide-vue-next'
import { useDesktopMedia } from '../../../composables/useDesktopMedia'
import { copyText } from '../../../utils/clipboard'
import { formatBytes, formatDate } from '../../../utils/format'
import { UserSubscriptionService, type ParsedInboundMeta } from '../services/subscription'
import type { UserItem } from '../types'
import type { StatusFilterType, UserSpeedState } from '../composables/useUserList'

import Table from '../../../components/ui/Table.vue'
import TableHeader from '../../../components/ui/TableHeader.vue'
import TableBody from '../../../components/ui/TableBody.vue'
import TableHead from '../../../components/ui/TableHead.vue'
import TableRow from '../../../components/ui/TableRow.vue'
import TableCell from '../../../components/ui/TableCell.vue'
import Button from '../../../components/ui/Button.vue'
import Badge from '../../../components/ui/Badge.vue'

interface Props {
  users: UserItem[]
  filteredUsers: UserItem[]
  selectedUserIds: number[]
  selectedUserIdSet?: Set<number>
  availableInbounds: any[]
  inboundMetaMap?: Map<string, ParsedInboundMeta>
  userSpeeds?: Record<string, UserSpeedState>
  currentInspectorUserId?: number | null
  onlineUsersCount: number
  enabledUsersCount: number
  attentionUsersCount: number
  isAllUsersSelected: boolean
  searchQuery: string
  statusFilter: StatusFilterType
  isUserExpired: (user: UserItem) => boolean
  getUserBadgeVariant: (
    user: UserItem
  ) => 'default' | 'secondary' | 'outline' | 'success' | 'warning' | 'destructive'
  getUserStatusText: (user: UserItem) => string
  getTrafficPercent: (user: UserItem) => number
  getTrafficProgressClass: (user: UserItem) => string
}

const props = defineProps<Props>()
const { isDesktop } = useDesktopMedia()

const emit = defineEmits<{
  (e: 'update:searchQuery', val: string): void
  (e: 'update:statusFilter', val: StatusFilterType): void
  (e: 'update:selectedUserIds', val: number[]): void
  (e: 'toggle-select-all'): void
  (e: 'clear-selection'): void
  (e: 'add'): void
  (e: 'inspect', user: UserItem): void
  (e: 'edit', user: UserItem): void
  (e: 'share', user: UserItem): void
  (e: 'history', user: UserItem): void
  (e: 'delete', id: number): void
  (e: 'batch-renew', days: number): void
  (e: 'batch-reset-traffic'): void
  (e: 'batch-set-status', enabled: boolean): void
  (e: 'batch-delete'): void
}>()

const selectedIdSet = computed(() => props.selectedUserIdSet ?? new Set(props.selectedUserIds))

const resolvedInboundMap = computed(
  () => props.inboundMetaMap ?? UserSubscriptionService.buildInboundMetaMap(props.availableInbounds)
)

const userDisplayRows = computed(() => {
  const inbMap = resolvedInboundMap.value
  return props.filteredUsers.map((user) => {
    const tags = UserSubscriptionService.getNodeTags(user, inbMap)
    const visibleTags = tags.slice(0, 3).map((tag) => ({
      tag,
      routesCount: UserSubscriptionService.getSubRoutesCount(tag, inbMap, user),
    }))
    const hiddenCount = Math.max(0, tags.length - 3)
    return {
      user,
      visibleTags,
      hiddenCount,
      hiddenTitle: hiddenCount > 0 ? tags.slice(3).join(', ') : '',
      totalTagCount: tags.length,
    }
  })
})

const getUserSpeed = (user: UserItem): UserSpeedState => {
  const live = props.userSpeeds?.[user.email]
  if (live) return live
  return {
    upSpeed: user.upSpeed || 0,
    downSpeed: user.downSpeed || 0,
    isOnline: Boolean(user.isOnline),
  }
}

const onSearchInput = (e: Event) => {
  const target = e.target as HTMLInputElement
  emit('update:searchQuery', target.value)
}

const onStatusFilterChange = (e: Event) => {
  const target = e.target as HTMLSelectElement
  emit('update:statusFilter', target.value as StatusFilterType)
}

const onUserCheck = (userId: number) => {
  const next = new Set(selectedIdSet.value)
  if (next.has(userId)) {
    next.delete(userId)
  } else {
    next.add(userId)
  }
  emit('update:selectedUserIds', Array.from(next))
}
</script>
