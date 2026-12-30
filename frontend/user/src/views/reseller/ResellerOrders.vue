<template>
  <div class="space-y-5">
    <ResellerSectionHeader v-if="!compact" :title="t('resellerConsole.orders.title')" :description="t('resellerConsole.orders.description')" />

    <ResellerSalesMetrics v-if="stats" :stats="stats" />

    <ResellerLookupForm
      v-if="compact" v-model="filters.keyword" type="search" :loading="loading"
      :placeholder="t('resellerConsole.orders.search')" @search="reload"
    />
    <ResellerFilterBar v-else @search="reload" @reset="resetFilters">
      <template #fields>
        <Input v-model="filters.keyword" :placeholder="t('resellerConsole.orders.search')" :aria-label="t('resellerConsole.orders.search')" />
        <Select v-model="filters.status">
          <SelectTrigger>
            <SelectValue :placeholder="t('resellerConsole.orders.statusAll')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{{ t('resellerConsole.orders.statusAll') }}</SelectItem>
            <SelectItem v-for="status in statusOptions" :key="status" :value="status">{{ statusLabel(status) }}</SelectItem>
          </SelectContent>
        </Select>
        <div class="flex flex-col gap-1">
          <Label class="text-xs text-muted-foreground">{{ t('resellerConsole.common.dateFrom') }}</Label>
          <Input v-model="filters.created_from" type="date" />
        </div>
        <div class="flex flex-col gap-1">
          <Label class="text-xs text-muted-foreground">{{ t('resellerConsole.common.dateTo') }}</Label>
          <Input v-model="filters.created_to" type="date" />
        </div>
      </template>
    </ResellerFilterBar>

    <p v-if="compact && loading" role="status" class="text-sm text-muted-foreground">{{ t('resellerConsole.common.loading') }}</p>
    <ResellerPageState v-else-if="loading" loading :title="t('resellerConsole.common.loading')" />
    <ResellerPageState
      v-else-if="error"
      :title="t('resellerConsole.common.loadFailed')"
      :description="error !== 'error' ? error : undefined"
      :icon="AlertTriangle"
    >
      <Button type="button" variant="outline" size="sm" @click="reload">
        {{ t('resellerConsole.common.retry') }}
      </Button>
    </ResellerPageState>
    <ResellerPageState
      v-else-if="rows.length === 0 && hasActiveFilter"
      :title="t('resellerConsole.common.noFilterResult')"
      :icon="ShoppingBag"
    >
      <Button type="button" variant="outline" size="sm" @click="resetFilters">
        {{ t('resellerConsole.common.reset') }}
      </Button>
    </ResellerPageState>
    <ResellerPageState v-else-if="rows.length === 0" :title="t('resellerConsole.orders.empty')" :icon="ShoppingBag" />

    <template v-else>
      <!-- 桌面表 -->
      <ResellerDataTable class="hidden lg:block">
        <TableHeader>
          <TableRow class="bg-muted/50">
            <TableHead class="px-4">{{ t('resellerConsole.orders.orderNo') }} / {{ t('resellerConsole.orderDetail.product') }}</TableHead>
            <TableHead class="px-4">{{ t('resellerConsole.orders.status') }}</TableHead>
            <TableHead class="px-4 text-right">{{ t('resellerConsole.orders.totalAmount') }}</TableHead>
            <TableHead class="px-4 text-right">{{ t('resellerConsole.sales.commission') }}</TableHead>
            <TableHead class="px-4">
              <span class="inline-flex items-center gap-1">
                {{ t('resellerConsole.orders.profitStatus') }}
                <ResellerHint :text="t('resellerConsole.orders.profitHelp')" />
              </span>
            </TableHead>
            <TableHead class="px-4">{{ t('resellerConsole.orders.createdAt') }}</TableHead>
            <TableHead class="px-4"></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow
            v-for="row in rows"
            :key="row.order_no"
            class="cursor-pointer"
            @click="goDetail(row.order_no)"
          >
            <TableCell class="min-w-48 space-y-1.5 px-4 py-3">
              <RouterLink :to="`/reseller/orders/${encodeURIComponent(row.order_no)}`" class="break-all text-xs tabular-nums text-primary hover:underline" @click.stop>
                {{ row.order_no }}
              </RouterLink>
              <ResellerOrderProducts :products="row.products" />
            </TableCell>
            <TableCell class="px-4 py-3"><ResellerStatusBadge :label="statusLabel(row.status)" :tone="statusTone(row.status)" /></TableCell>
            <TableCell class="px-4 py-3 text-right tabular-nums text-xs">{{ formatResellerConsoleAmount(row.total_amount, row.currency) }}</TableCell>
            <TableCell class="px-4 py-3 text-right tabular-nums text-xs">{{ formatResellerConsoleAmount(row.net_commission, row.currency) }}</TableCell>
            <TableCell class="px-4 py-3"><ResellerStatusBadge :label="profitLabel(row.profit_status)" :tone="profitTone(row.profit_status)" /></TableCell>
            <TableCell class="px-4 py-3 text-xs text-muted-foreground">{{ formatResellerConsoleDate(row.created_at) }}</TableCell>
            <TableCell class="px-4 py-3 text-right">
              <ChevronRight class="ml-auto h-4 w-4 text-muted-foreground" />
            </TableCell>
          </TableRow>
        </TableBody>
      </ResellerDataTable>

      <!-- 移动卡片 -->
      <div class="space-y-3 lg:hidden">
        <RouterLink v-for="row in rows" :key="row.order_no" :to="`/reseller/orders/${encodeURIComponent(row.order_no)}`" class="block">
          <ResellerRecordCard>
            <template #header>
              <span class="min-w-0 truncate tabular-nums text-xs font-semibold text-foreground">{{ row.order_no }}</span>
              <ResellerStatusBadge :label="statusLabel(row.status)" :tone="statusTone(row.status)" />
            </template>
            <div class="col-span-2">
              <dt class="sr-only">{{ t('resellerConsole.orderDetail.product') }}</dt>
              <dd><ResellerOrderProducts :products="row.products" /></dd>
            </div>
            <div>
              <dt class="text-muted-foreground">{{ t('resellerConsole.orders.totalAmount') }}</dt>
              <dd class="mt-0.5 tabular-nums text-foreground">{{ formatResellerConsoleAmount(row.total_amount, row.currency) }}</dd>
            </div>
            <div>
              <dt class="text-muted-foreground">{{ t('resellerConsole.sales.commission') }}</dt>
              <dd class="mt-0.5 tabular-nums text-foreground">{{ formatResellerConsoleAmount(row.net_commission, row.currency) }}</dd>
            </div>
            <div>
              <dt class="text-muted-foreground">{{ t('resellerConsole.orders.profitStatus') }}</dt>
              <dd class="mt-0.5"><ResellerStatusBadge :label="profitLabel(row.profit_status)" :tone="profitTone(row.profit_status)" /></dd>
            </div>
            <div>
              <dt class="text-muted-foreground">{{ t('resellerConsole.orders.createdAt') }}</dt>
              <dd class="mt-0.5 text-foreground">{{ formatResellerConsoleDate(row.created_at) }}</dd>
            </div>
          </ResellerRecordCard>
        </RouterLink>
      </div>

      <div v-if="pagination.total_page > 1" class="flex flex-wrap items-center justify-center gap-3">
        <Button variant="outline" size="sm" :disabled="pagination.page <= 1" @click="goPage(pagination.page - 1)">
          {{ t('orders.prevPage') }}
        </Button>
        <span class="rounded-full border bg-card px-4 py-1.5 text-sm text-muted-foreground">
          {{ t('orders.pageInfo', { page: pagination.page, total: pagination.total_page }) }}
        </span>
        <Button variant="outline" size="sm" :disabled="pagination.page >= pagination.total_page" @click="goPage(pagination.page + 1)">
          {{ t('orders.nextPage') }}
        </Button>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { AlertTriangle, ChevronRight, ShoppingBag } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import ResellerDataTable from '../../components/reseller-console/ResellerDataTable.vue'
import ResellerFilterBar from '../../components/reseller-console/ResellerFilterBar.vue'
import ResellerHint from '../../components/reseller-console/ResellerHint.vue'
import ResellerLookupForm from '../../components/reseller-console/ResellerLookupForm.vue'
import ResellerOrderProducts from '../../components/reseller-console/ResellerOrderProducts.vue'
import ResellerSalesMetrics from '../../components/reseller-console/ResellerSalesMetrics.vue'
import ResellerPageState from '../../components/reseller-console/ResellerPageState.vue'
import ResellerRecordCard from '../../components/reseller-console/ResellerRecordCard.vue'
import ResellerSectionHeader from '../../components/reseller-console/ResellerSectionHeader.vue'
import ResellerStatusBadge, { type ResellerBadgeTone } from '../../components/reseller-console/ResellerStatusBadge.vue'
import { useResellerOrders } from '../../composables/reseller/useResellerOrders'
import {
  formatResellerConsoleAmount,
  formatResellerConsoleDate,
  resellerOrderStatusTone,
  resellerProfitStatusKey,
} from '../../utils/resellerConsole'

const { t, te } = useI18n()
const router = useRouter()
const { loading, error, rows, stats, pagination, load, loadStats } = useResellerOrders()
const props = defineProps<{ compact?: boolean }>()
const filters = reactive({ keyword: '', status: 'all', created_from: '', created_to: '' })

const statusOptions = ['pending_payment', 'paid', 'fulfilling', 'partially_delivered', 'delivered', 'completed', 'partially_refunded', 'refunded', 'canceled']

const statusLabel = (status?: string) => {
  if (!status) return '-'
  const key = `resellerConsole.orders.statusMap.${status}`
  return te(key) ? t(key) : status
}
const statusTone = (status?: string) => resellerOrderStatusTone(status) as ResellerBadgeTone

const profitLabel = (status?: string) => t(`resellerConsole.orders.profit.${resellerProfitStatusKey(status)}`)
const profitTone = (status?: string): ResellerBadgeTone => {
  if (status === 'credited') return 'success'
  if (status === 'pending') return 'warning'
  return 'neutral'
}

const currentParams = () => ({
  keyword: filters.keyword.trim() || undefined,
  status: filters.status && filters.status !== 'all' ? filters.status : undefined,
  created_from: filters.created_from || undefined,
  created_to: filters.created_to || undefined,
})

const applied = ref(currentParams())
const hasActiveFilter = computed(() => Object.values(applied.value).some(Boolean))
const goPage = (page: number) => load({ ...applied.value, page, page_size: props.compact ? 5 : 20 })
const reload = () => {
  applied.value = currentParams()
  void goPage(1)
  if (!props.compact) void loadStats(applied.value)
}
const goDetail = (orderNo: string) => router.push(`/reseller/orders/${encodeURIComponent(orderNo)}`)

const resetFilters = () => {
  filters.keyword = ''
  filters.status = 'all'
  filters.created_from = ''
  filters.created_to = ''
  void reload()
}

onMounted(reload)
</script>
