<template>
  <div class="min-w-0 space-y-5">
    <section class="rounded-2xl border bg-card p-5 shadow-sm sm:p-7" :aria-busy="loading">
      <PanelHeading
        :title="t('personalCenter.tabs.referrals')"
        :icon="UsersRound"
        :description="summary?.policy.enabled && !summary.frozen ? t('referral.description', { rate: summary.policy.reward_percent }) : undefined"
      >
        <template v-if="!summary" #actions>
          <Button type="button" size="sm" variant="outline" :disabled="loading" @click="load(page)">
            <RefreshCw class="size-4" :class="{ 'animate-spin': loading }" />
            {{ t('referral.refresh') }}
          </Button>
        </template>
      </PanelHeading>
      <p v-if="error" role="alert" class="mb-4 text-sm text-destructive">{{ error }}</p>
      <p v-if="!summary && loading" role="status" class="text-sm text-muted-foreground">{{ t('common.loading') }}</p>

      <template v-if="summary">
        <div class="grid gap-5 md:grid-cols-2 md:gap-7">
          <div class="min-w-0 rounded-xl bg-secondary p-5">
            <div class="flex items-center gap-2 text-sm font-semibold text-foreground">
              <Coins class="size-4" />{{ t('referral.available') }}
            </div>
            <div class="mt-2 break-all text-3xl font-bold tabular-nums text-foreground">{{ number(summary.available) }}</div>
            <p v-if="!summary.frozen" class="mt-1 text-sm text-muted-foreground">
              {{ t('referral.value', { amount: centsToAmount(summary.available) }) }}
            </p>
            <dl class="mt-4 grid grid-cols-2 gap-3 border-t pt-4">
              <div v-for="key in balanceKeys" :key="key" class="min-w-0">
                <dt class="text-xs text-muted-foreground">{{ t('referral.' + key) }}</dt>
                <dd class="mt-1 break-all font-semibold tabular-nums">{{ number(summary[key]) }}</dd>
              </div>
            </dl>
            <p v-if="summary.debt" class="mt-3 text-xs text-muted-foreground">{{ t('referral.debtHint') }}</p>
          </div>
          <div class="order-first flex min-w-0 flex-col gap-5 md:order-last">
            <dl class="order-last grid grid-cols-2 gap-3 md:order-first">
              <div v-for="key in invitationKeys" :key="key">
                <dt class="text-xs text-muted-foreground">{{ t('referral.' + key) }}</dt>
                <dd class="mt-1 text-2xl font-semibold tabular-nums">{{ number(summary[key]) }}</dd>
              </div>
            </dl>
            <p v-if="summary.frozen || !summary.policy.enabled || !summary.code" class="rounded-xl border p-4 text-sm text-muted-foreground">
              {{ t(summary.frozen ? 'referral.frozen' : 'referral.paused') }}
            </p>
            <div v-else class="space-y-3 border-b pb-4 md:border-b-0 md:border-t md:pb-0 md:pt-4">
              <div class="text-xs text-muted-foreground">{{ t('referral.myCode') }}</div>
              <div class="flex flex-wrap items-center justify-between gap-2">
                <strong class="select-all break-all font-mono text-xl font-bold tracking-wider">{{ summary.code }}</strong>
                <Button type="button" variant="outline" size="sm" @click="copy(summary.code)">
                  <Copy class="size-4" />{{ t('referral.copyCode') }}
                </Button>
              </div>
              <p class="select-all break-all text-xs text-muted-foreground">{{ link }}</p>
              <Button type="button" class="w-full" @click="copy(link)">
                <Link2 class="size-4" />{{ t('referral.copyLink') }}
              </Button>
            </div>
          </div>
        </div>
        <details class="mt-5 text-sm">
          <summary class="cursor-pointer font-semibold">{{ t('referral.rules') }}</summary>
          <ul class="mt-3 list-disc space-y-2 pl-5 leading-relaxed text-muted-foreground">
            <li>{{ t('referral.firstOrder', { rate: summary.policy.reward_percent, hours: summary.policy.hold_hours }) }}</li>
            <li>{{ t('referral.redemption', { rate: summary.policy.redeem_percent }) }}</li>
            <li>{{ t('referral.returns') }}</li>
          </ul>
        </details>
      </template>
    </section>

    <section v-if="summary" class="min-w-0 rounded-2xl border bg-card p-5 shadow-sm sm:p-7" :aria-busy="loading">
      <div class="mb-3 flex flex-wrap gap-2">
        <Button v-for="key in tabs" :key="key" type="button" :variant="tab === key ? 'default' : 'outline'"
          size="sm" :aria-pressed="tab === key" :disabled="loading" @click="switchTab(key)">
          {{ t('referral.' + key) }}
        </Button>
        <Button type="button" size="icon-sm" variant="ghost" :disabled="loading" class="ml-auto" :aria-label="t('referral.refresh')" @click="load(page)">
          <RefreshCw class="size-4" :class="{ 'animate-spin': loading }" />
        </Button>
      </div>
      <p v-if="!summary[tab]?.length" class="py-8 text-center text-sm text-muted-foreground">{{ t('referral.empty') }}</p>
      <ul v-else-if="tab === 'invitations'" class="divide-y">
        <li v-for="(row, index) in summary.invitations" :key="index" class="flex flex-wrap items-center justify-between gap-2 py-4 text-sm">
          <div>
            <div class="font-semibold">{{ t('referral.status.' + row.status) }}</div>
            <div class="mt-1 text-xs text-muted-foreground">{{ t('referral.registeredAt', { date: date(row.created_at) }) }}</div>
            <div v-if="row.status === 'pending' && row.available_at" class="mt-1 text-xs text-muted-foreground">
              {{ t('referral.availableAt', { date: date(row.available_at) }) }}
            </div>
          </div>
          <span v-if="row.paid" class="font-semibold tabular-nums">{{ t('referral.coins', { count: number(row.coins) }) }}</span>
        </li>
      </ul>
      <ul v-else class="divide-y">
        <li v-for="row in summary.ledger" :key="row.id" class="flex flex-wrap items-center justify-between gap-2 py-4 text-sm">
          <div>
            <div class="font-semibold">{{ t('referral.kind.' + row.kind) }}</div>
            <div class="mt-1 text-xs text-muted-foreground">{{ date(row.created_at) }}</div>
          </div>
          <div class="text-right tabular-nums">
            <div class="font-semibold">{{ t('referral.coins', { count: number(row.coins) }) }}</div>
            <div class="mt-1 text-xs text-muted-foreground">{{ t('referral.after', { count: number(row.available_after) }) }}</div>
          </div>
        </li>
      </ul>
      <PaginationNav :current-page="page" :total-pages="totalPages" :loading="loading" compact :scroll-top="false" @change-page="load" />
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Coins, Copy, Link2, RefreshCw, UsersRound } from 'lucide-vue-next'
import PaginationNav from '@/components/PaginationNav.vue'
import PanelHeading from '@/components/shared/PanelHeading.vue'
import { Button } from '@/components/ui/button'
import { referralAPI, type ReferralSummary } from '@/api/referral'
import { toast } from '@/composables/useToast'
import { centsToAmount } from '@/utils/money'
import { copyText } from '@/utils/clipboard'
import { referralLink } from '@/utils/referral'

const { t, locale } = useI18n()
const summary = ref<ReferralSummary>()
const loading = ref(false)
const error = ref('')
const page = ref(1)
const pageSize = 10
const tabs = ['invitations', 'ledger'] as const
const tab = ref<typeof tabs[number]>('invitations')
const balanceKeys = ['pending', 'locked', 'total_earned', 'debt'] as const
const invitationKeys = ['invited_count', 'paid_count'] as const
const totalPages = computed(() => {
  const count = tab.value === 'invitations' ? summary.value?.invited_count : summary.value?.ledger_total
  return Math.ceil((count || 0) / pageSize)
})
const link = computed(() => summary.value?.code ? referralLink(window.location.origin, summary.value.code) : '')
const number = (value: number) => value.toLocaleString(locale.value)
const date = (value: string) => new Date(value).toLocaleString(locale.value)

const copy = async (value: string) => {
  try {
    await copyText(value)
    toast.success(t('referral.copied'))
  } catch {
    toast.error(t('referral.copyFailed'))
  }
}

const load = async (nextPage: number, nextTab = tab.value) => {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    summary.value = (await referralAPI.me(nextPage, pageSize)).data.data
    page.value = nextPage
    tab.value = nextTab
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('common.api.requestFailed')
  } finally {
    loading.value = false
  }
}

const switchTab = (nextTab: typeof tabs[number]) => {
  if (page.value === 1) tab.value = nextTab
  else void load(1, nextTab)
}

onMounted(() => load(1))
</script>
