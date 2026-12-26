<template>
  <div class="space-y-5">
    <ResellerSectionHeader :title="t('resellerConsole.downlineOrders.title')" :description="t('resellerConsole.downlineOrders.description')" />

    <ResellerFilterBar @search="reload" @reset="resetFilters">
      <template #fields>
        <Input v-model.trim="filters.order_no" :placeholder="t('resellerConsole.orders.search')" />
        <Select v-model="filters.status">
          <SelectTrigger>
            <SelectValue :placeholder="t('resellerConsole.orders.statusAll')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{{ t('resellerConsole.orders.statusAll') }}</SelectItem>
            <SelectItem v-for="status in RESELLER_ORDER_FILTER_STATUSES" :key="status" :value="status">{{ statusLabel(status) }}</SelectItem>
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

    <ResellerPageState v-if="loading" loading :title="t('resellerConsole.common.loading')" />
    <ResellerPageState
      v-else-if="error"
      :title="t('resellerConsole.common.loadFailed')"
      :description="error !== 'error' ? error : undefined"
      :icon="AlertTriangle"
    >
      <Button type="button" variant="outline" size="sm" @click="reload">{{ t('resellerConsole.common.retry') }}</Button>
    </ResellerPageState>
    <ResellerPageState v-else-if="rows.length === 0" :title="t('resellerConsole.downlineOrders.empty')" :icon="ClipboardList" />

    <template v-else>
      <ResellerRecordCard v-for="row in rows" :key="row.order_no">
        <template #header>
          <div class="min-w-0">
            <div class="break-all tabular-nums text-xs font-semibold text-foreground">{{ row.order_no }}</div>
            <div class="mt-1 text-xs text-muted-foreground">
              {{ t('resellerConsole.downlineOrders.downline') }}: {{ row.downline_label }} · {{ formatResellerConsoleDate(row.created_at) }}
            </div>
          </div>
          <ResellerStatusBadge :label="statusLabel(row.status)" :tone="statusTone(row.status)" />
        </template>

        <div class="col-span-2 space-y-2 rounded-lg bg-muted/40 p-3">
          <div v-for="(item, i) in row.items" :key="i" class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="text-sm font-medium text-foreground">{{ getLocalizedText(item.title) }}</div>
              <div class="mt-0.5 text-muted-foreground">{{ skuText(item) }}</div>
            </div>
            <span class="shrink-0 tabular-nums text-muted-foreground">×{{ item.quantity }}</span>
          </div>
        </div>
        <div>
          <dt class="text-muted-foreground">{{ t('resellerConsole.downlineOrders.cost') }}</dt>
          <dd class="mt-0.5 tabular-nums text-foreground">{{ formatResellerConsoleAmount(row.cost_amount, row.currency) }}</dd>
        </div>
        <div>
          <dt class="text-muted-foreground">{{ t('resellerConsole.downlineOrders.supply') }}</dt>
          <dd class="mt-0.5 tabular-nums text-foreground">{{ formatResellerConsoleAmount(row.supply_amount, row.currency) }}</dd>
        </div>

        <template #footer>
          <span class="text-xs text-muted-foreground">
            {{ t('resellerConsole.downlineOrders.profit') }}
            <span class="ml-1 tabular-nums text-base font-bold" :class="profitAmountClass(row.profit_status)">{{ formatResellerConsoleAmount(row.profit_amount, row.currency) }}</span>
          </span>
          <ResellerStatusBadge :label="profitLabel(row.profit_status)" :tone="profitTone(row.profit_status)" />
        </template>
      </ResellerRecordCard>
      <ResellerPagination :page="pagination.page" :total-page="pagination.total_page" @change="(page) => load({ ...currentParams(), page })" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, ClipboardList } from 'lucide-vue-next'
import { resellerAPI, type ResellerDownlineOrderData } from '../../api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import ResellerFilterBar from '../../components/reseller-console/ResellerFilterBar.vue'
import ResellerPageState from '../../components/reseller-console/ResellerPageState.vue'
import ResellerPagination from '../../components/reseller-console/ResellerPagination.vue'
import ResellerRecordCard from '../../components/reseller-console/ResellerRecordCard.vue'
import ResellerSectionHeader from '../../components/reseller-console/ResellerSectionHeader.vue'
import ResellerStatusBadge from '../../components/reseller-console/ResellerStatusBadge.vue'
import { useLocalized } from '../../composables/useProduct'
import { useResellerOrderLabels } from '../../composables/reseller/useResellerOrderLabels'
import { useResellerPagedList } from '../../composables/reseller/useResellerPagedList'
import { RESELLER_ORDER_FILTER_STATUSES } from '../../constants/reseller'
import { formatResellerConsoleAmount, formatResellerConsoleDate } from '../../utils/resellerConsole'
import { formatResellerOrderItemSkuText } from '../../utils/resellerOrderDisplay'

const { t, locale } = useI18n()
const { getLocalizedText } = useLocalized()
const { statusLabel, statusTone, profitLabel, profitTone, profitAmountClass } = useResellerOrderLabels()
const { loading, error, rows, pagination, load } = useResellerPagedList<ResellerDownlineOrderData>(resellerAPI.downlineOrders)
const filters = reactive({ order_no: '', status: 'all', created_from: '', created_to: '' })

const skuText = (item: unknown) => formatResellerOrderItemSkuText(item, {
  locale: locale.value,
  fallback: t('productDetail.skuFallback'),
})

const currentParams = () => ({
  order_no: filters.order_no || undefined,
  status: filters.status === 'all' ? undefined : filters.status,
  created_from: filters.created_from || undefined,
  created_to: filters.created_to || undefined,
})
const reload = () => load({ ...currentParams(), page: 1 })
const resetFilters = () => {
  Object.assign(filters, { order_no: '', status: 'all', created_from: '', created_to: '' })
  void reload()
}

onMounted(reload)
</script>
