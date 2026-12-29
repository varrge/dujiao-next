<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDownRight, ArrowUpRight } from 'lucide-vue-next'
import { Card } from '@/components/ui/card'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import type { ResellerCommissionTrend } from '../../api/types'
import { commissionChange, commissionChart, commissionPeriod, commissionTimestamp } from '../../utils/resellerCommission'
import { formatResellerConsoleAmount } from '../../utils/resellerConsole'

const props = defineProps<{ trend?: ResellerCommissionTrend }>()
const { t, locale } = useI18n()
const selectedCurrency = defineModel<string>('currency', { required: true })
const selected = computed(() => {
  const rows = props.trend?.currencies || []
  return rows.find(row => row.currency === selectedCurrency.value)
    || rows.find(row => Number(row.daily[row.daily.length - 1]?.net))
    || rows[0]
})
const activeBar = ref('')
const percent = computed(() => new Intl.NumberFormat(locale.value, { style: 'percent', maximumFractionDigits: 1 }))
const compact = computed(() => new Intl.NumberFormat(locale.value, { notation: 'compact', maximumSignificantDigits: 3 }))

const charts = computed(() => {
  const trend = props.trend
  if (!trend) return []
  const row = selected.value
  return (['daily', 'weekly'] as const).map(key => {
    const weekly = key === 'weekly'
    const points = row?.[key] || []
    const current = points[points.length - 1]?.net ?? '0.00'
    const previous = weekly ? row?.last_week_same_time : row?.yesterday_same_time
    const change = previous ? commissionChange(current, previous) : null
    const { baseline, bars } = commissionChart(points)
    return {
      key,
      range: t(weekly ? 'resellerConsole.commissionTrend.weeks' : 'resellerConsole.commissionTrend.days'),
      comparison: t(weekly ? 'resellerConsole.commissionTrend.vsWeek' : 'resellerConsole.commissionTrend.vsDay'),
      current,
      change,
      increased: Number(change?.delta) > 0,
      baseline,
      bars: bars.map(bar => ({
        ...bar,
        id: key + bar.start,
        date: bar.start.slice(5).replace('-', '/'),
        label: Math.abs(bar.amount) >= 1000 ? compact.value.format(bar.amount) : String(bar.amount),
        detail: `${commissionPeriod(bar.start, weekly, trend.as_of)} · ${formatResellerConsoleAmount(bar.net, row?.currency)}`,
      })),
    }
  })
})
</script>

<template>
  <Card class="min-w-0 p-4 sm:p-5" role="region" :aria-label="t('resellerConsole.commissionTrend.title')">
    <div v-if="!trend" role="alert" class="text-sm text-muted-foreground">
      {{ t('resellerConsole.commissionTrend.title') }} · {{ t('resellerConsole.sales.failed') }}
    </div>
    <template v-else>
      <div v-if="trend.currencies.length > 1" class="mb-4 flex items-center justify-between">
        <h3 class="text-sm font-bold">{{ t('resellerConsole.commissionTrend.title') }}</h3>
        <Select :model-value="selected?.currency" @update:model-value="selectedCurrency = String($event)">
          <SelectTrigger class="h-8 w-auto gap-2 text-xs" :aria-label="t('personalCenter.reseller.withdrawCurrencyLabel')">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="row in trend.currencies" :key="row.currency" :value="row.currency">{{ row.currency }}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="grid divide-y md:grid-cols-2 md:divide-x md:divide-y-0">
        <figure v-for="chart in charts" :key="chart.key" class="min-w-0 first:pb-5 last:pt-5 md:first:pr-6 md:first:pb-0 md:last:pt-0 md:last:pl-6">
          <figcaption class="flex flex-wrap items-end justify-between gap-x-2 gap-y-1">
            <div class="max-w-full min-w-min basis-1/2">
              <h3 class="flex flex-wrap items-center gap-x-2 text-sm font-bold">
                {{ t('resellerConsole.commissionTrend.' + chart.key) }}
                <span class="text-xs font-normal text-muted-foreground">{{ chart.range }}</span>
              </h3>
              <p class="mt-1 flex flex-wrap items-baseline gap-x-1.5">
                <strong class="min-w-0 text-2xl font-bold tabular-nums wrap-break-word sm:text-[1.75rem]" :class="Number(chart.current) < 0 ? 'text-danger' : 'text-success'">
                  {{ formatResellerConsoleAmount(chart.current) }}
                </strong>
                <span class="text-xs font-medium text-muted-foreground">{{ selected?.currency }}</span>
              </p>
            </div>
            <div v-if="chart.change" class="ml-auto min-w-0 pb-1 text-right text-xs text-muted-foreground">
              {{ chart.comparison }}
              <p v-if="Number(chart.change.delta)" class="mt-1 flex flex-wrap items-center justify-end gap-1 font-semibold tabular-nums"
                :class="chart.increased ? 'text-success' : 'text-danger'">
                <component :is="chart.increased ? ArrowUpRight : ArrowDownRight" class="size-4" aria-hidden="true" />
                <span class="break-all">{{ chart.increased ? '+' : '' }}{{ formatResellerConsoleAmount(chart.change.delta) }}</span>
                <span v-if="chart.change.rate !== null">({{ percent.format(chart.change.rate) }})</span>
              </p>
              <p v-else class="mt-1 font-medium">{{ t('resellerConsole.commissionTrend.unchanged') }}</p>
            </div>
          </figcaption>

          <div v-if="chart.bars.length" class="relative mt-3 flex pt-5 text-center text-[10px] tabular-nums sm:text-[11px]">
            <div class="pointer-events-none absolute inset-x-0 top-5 h-20" aria-hidden="true">
              <div class="absolute inset-x-0 top-1/2 border-t border-dashed border-border/60"></div>
              <div class="absolute inset-x-0 border-t" :style="{ bottom: chart.baseline + '%' }"></div>
            </div>
            <button v-for="(bar, index) in chart.bars" :key="bar.id" type="button"
              class="min-w-0 flex-1 cursor-pointer rounded-md focus-visible:outline-2 focus-visible:outline-ring"
              :aria-label="bar.detail"
              @pointerenter="activeBar = bar.id" @pointerleave="activeBar = ''"
              @focus="activeBar = bar.id" @blur="activeBar = ''" @click="activeBar = bar.id" @keydown.esc="activeBar = ''">
              <span class="@container relative block h-20" :class="{ 'mb-5': chart.baseline > 0 }">
                <span class="absolute left-1/2 w-1/2 max-w-8 -translate-x-1/2 transition-opacity"
                  :class="[
                    bar.amount < 0 ? 'rounded-b-md bg-danger' : bar.amount > 0 ? 'rounded-t-md bg-success' : 'bg-muted-foreground/40',
                    index === chart.bars.length - 1 || activeBar === bar.id ? 'opacity-100' : 'opacity-45',
                  ]"
                  :style="{
                    [bar.amount < 0 ? 'top' : 'bottom']: (bar.amount < 0 ? 100 - chart.baseline : chart.baseline) + '%',
                    height: `max(2px, ${bar.height}%)`,
                  }"></span>
                <span class="absolute inset-x-0 truncate text-[clamp(9px,26cqi,11px)] font-medium tracking-tight"
                  :class="index === chart.bars.length - 1 ? 'font-bold' : 'text-ink-secondary'"
                  :style="bar.amount < 0 ? { top: (100 - bar.bottom) + '%' } : { bottom: (bar.bottom + bar.height) + '%' }">
                  {{ bar.label }}
                </span>
              </span>
              <span class="mt-1.5 block" :class="index === chart.bars.length - 1 ? 'font-bold' : 'text-muted-foreground'">{{ bar.date }}</span>
              <span v-if="activeBar === bar.id" aria-hidden="true"
                class="pointer-events-none absolute inset-x-0 top-0 z-10 mx-auto w-fit max-w-full rounded-md bg-foreground px-2 py-1 text-xs text-background shadow-sm">
                {{ bar.detail }}
              </span>
            </button>
          </div>
        </figure>
      </div>
      <p v-if="!selected" class="mt-3 text-center text-sm text-muted-foreground">{{ t('resellerConsole.commissionTrend.empty') }}</p>
      <div class="mt-4 flex flex-wrap justify-between gap-x-4 gap-y-1 border-t pt-3 text-xs text-muted-foreground">
        <span>{{ t('resellerConsole.commissionTrend.scope') }}</span>
        <time :datetime="trend.as_of">{{ t('resellerConsole.commissionTrend.asOf', { time: commissionTimestamp(trend.as_of) }) }}</time>
      </div>
    </template>
  </Card>
</template>
