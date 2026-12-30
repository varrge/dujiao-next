<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAdminAuthStore } from '@/stores/auth'
import ComplianceGuardWrapper from '@/components/ComplianceGuardWrapper.vue'
import ListPagination from '@/components/ListPagination.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { formatDate } from '@/utils/format'
import { notifySuccess } from '@/utils/notify'

type Site = { id: number; name: string; domain?: string }
type Policy = { enabled: boolean; reward_percent: number; hold_hours: number; redeem_percent: number }
type Account = {
  user_id: number; code: string; available: number; pending: number; locked: number; debt: number
  recent_invites: number; recent_reversals: number; frozen: boolean; reason?: string
}
type Invitation = {
  inviter_id: number; invitee_id: number; skipped_at?: string; order_id?: number; coins: number; total_cents: number
  reward_percent: number; created_at: string; available_at?: string; settled_at?: string
}
type Entry = {
  id: number; user_id: number; order_id: number; kind: string; coins: number; created_at: string
  available_after: number; pending_after: number; locked_after: number; debt_after: number
  reason?: string; admin_id?: number
}

const { t } = useI18n()
const auth = useAdminAuthStore()
const label = (key: string) => t('admin.referrals.' + key)
const canEdit = computed(() => auth.hasPermission('PUT:/admin/referrals/policy'))
const canFreeze = computed(() => auth.hasPermission('PATCH:/admin/referrals/accounts/:id/freeze'))
const tabs = ['accounts', 'bindings', 'ledger'] as const
type Tab = typeof tabs[number]
const visibleTabs = computed(() => tabs.filter(key => auth.hasPermission('GET:/admin/referrals/' + key)))
const tab = ref<Tab>(visibleTabs.value[0] || 'accounts')
const columns = {
  accounts: ['user', 'code', 'available', 'pending', 'locked', 'debt', 'recent', 'state'],
  bindings: ['inviter', 'invitee', 'registered', 'order', 'amount', 'rate', 'reward', 'due'],
  ledger: ['time', 'user', 'order', 'kind', 'coins', 'available', 'pending', 'locked', 'debt', 'reason'],
}
const numericFields = [
  { key: 'reward_percent', min: 1, max: 100 },
  { key: 'hold_hours', min: 0, max: 720 },
  { key: 'redeem_percent', min: 1, max: 99 },
] as const
const siteId = ref(0)
const sites = ref<Site[]>([])
const currentSite = ref<Site>()
const keyword = ref('')
const sitePage = ref(0)
const moreSites = ref(false)
const loadingSites = ref(false)
const siteLabel = (site: Site) => ['#' + site.id, site.name, site.domain].filter(Boolean).join(' · ')
const options = computed(() => {
  const current = currentSite.value
  return current && !sites.value.some(site => site.id === current.id) ? [current, ...sites.value] : sites.value
})
const policy = ref<Policy>()
const saving = ref(false)
const loading = ref(false)
const userId = ref('')
const review = ref(false)
const pagination = ref({ page: 1, total_page: 1, total: 0 })
const accounts = ref<Account[]>([])
const bindings = ref<Invitation[]>([])
const entries = ref<Entry[]>([])
const selected = ref<Account>()
const reason = ref('')
let requestID = 0

let policyRequest = 0
let searchTerm = ''
async function loadSites(page = 1) {
  if (loadingSites.value || !auth.hasPermission('GET:/admin/referrals/sites')) return
  loadingSites.value = true
  try {
    if (page === 1) searchTerm = keyword.value.trim()
    const { data } = await adminAPI.getReferralSites(page, searchTerm)
    sites.value = page === 1 ? data.data : [...sites.value, ...data.data]
    sitePage.value = page
    moreSites.value = page < data.pagination.total_page
  } finally {
    loadingSites.value = false
  }
}

async function loadPolicy() {
  const request = ++policyRequest
  const response = await adminAPI.getReferralPolicy(siteId.value)
  if (request === policyRequest) policy.value = response.data.data
}

async function switchSite(id: number) {
  if (saving.value || siteId.value === id) return
  const site = options.value.find(row => row.id === id)
  if (id !== 0 && !site) return
  siteId.value = id
  currentSite.value = site
  policy.value = undefined
  selected.value = undefined
  reason.value = userId.value = ''
  review.value = false
  accounts.value = []
  entries.value = []
  bindings.value = []
  pagination.value = { page: 1, total_page: 1, total: 0 }
  await Promise.allSettled([loadPolicy(), load()])
}

async function savePolicy() {
  if (!policy.value || !canEdit.value || saving.value) return
  saving.value = true
  try {
    const payload = { ...policy.value }
    for (const field of numericFields) payload[field.key] = Number(payload[field.key])
    const response = await adminAPI.updateReferralPolicy(siteId.value, payload)
    policy.value = response.data.data
    notifySuccess(t('admin.common.operationSuccess'))
  } finally {
    saving.value = false
  }
}

async function load(page = 1) {
  const current = ++requestID
  if (!visibleTabs.value.includes(tab.value)) return
  loading.value = true
  try {
    const response = await adminAPI.getReferralRows(tab.value, {
      site_id: siteId.value, page, page_size: 20, user_id: userId.value || undefined,
      review: tab.value === 'accounts' && review.value || undefined,
    })
    if (current !== requestID) return
    const data = response.data
    accounts.value = tab.value === 'accounts' ? data.data : []
    bindings.value = tab.value === 'bindings' ? data.data : []
    entries.value = tab.value === 'ledger' ? data.data : []
    pagination.value = data.pagination
  } catch {
    if (current === requestID) pagination.value = { page: 1, total_page: 1, total: 0 }
  } finally {
    if (current === requestID) loading.value = false
  }
}

async function changeFrozen() {
  const account = selected.value
  if (!account || !reason.value.trim() || saving.value) return
  saving.value = true
  try {
    await adminAPI.setReferralFreeze(siteId.value, account.user_id, !account.frozen, reason.value.trim())
    selected.value = undefined
    notifySuccess(t('admin.common.operationSuccess'))
    await load(pagination.value.page)
  } finally {
    saving.value = false
  }
}

onMounted(() => Promise.allSettled([loadSites(), loadPolicy(), load()]))
</script>

<template>
  <ComplianceGuardWrapper>
    <div class="space-y-5">
      <h1 class="text-2xl font-semibold">{{ label('title') }}</h1>
      <div class="flex flex-wrap items-center gap-3">
        <label for="referral-site" class="text-sm font-medium">{{ label('site') }}</label>
        <Select :model-value="String(siteId)" :disabled="saving" @update:model-value="value => switchSite(Number(value))">
          <SelectTrigger id="referral-site" class="w-full sm:w-80"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="0">{{ label('mainSite') }}</SelectItem>
            <SelectItem v-for="site in options" :key="site.id" :value="String(site.id)">{{ siteLabel(site) }}</SelectItem>
          </SelectContent>
        </Select>
        <form v-if="auth.hasPermission('GET:/admin/referrals/sites')" class="flex flex-wrap items-center gap-2" @submit.prevent="loadSites()">
          <Input v-model="keyword" class="w-56" :placeholder="label('searchSite')" :aria-label="label('searchSite')" />
          <Button variant="outline" type="submit" :disabled="loadingSites">{{ t('admin.common.search') }}</Button>
          <Button v-if="moreSites" variant="ghost" type="button" :disabled="loadingSites" @click="loadSites(sitePage + 1)">{{ label('moreSites') }}</Button>
        </form>
      </div>
      <form v-if="policy" class="space-y-4 rounded-xl border bg-card p-5 shadow-sm" @submit.prevent="savePolicy">
        <div class="flex items-center justify-between gap-3">
          <label for="open-referrals" class="font-semibold">{{ label('enabled') }}</label>
          <Switch id="open-referrals" v-model="policy.enabled" :disabled="!canEdit || saving" />
        </div>
        <div class="grid items-end gap-4 sm:grid-cols-3">
          <label v-for="field in numericFields" :key="field.key" class="space-y-2 text-sm">
            <span>{{ label(field.key) }}</span>
            <Input v-model="policy[field.key]" type="number" required :min="field.min" :max="field.max" :disabled="!canEdit || saving" />
          </label>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <p class="max-w-3xl text-xs leading-5 text-muted-foreground">{{ label('hint') }}</p>
          <Button v-if="canEdit" type="submit" :disabled="saving">{{ t('admin.common.save') }}</Button>
        </div>
      </form>
      <div v-if="visibleTabs.length" class="overflow-hidden rounded-xl border bg-card shadow-sm">
        <div class="flex flex-wrap items-center justify-between gap-4 p-4">
          <div class="flex flex-wrap gap-1">
            <Button v-for="key in visibleTabs" :key="key" size="sm" :variant="tab === key ? 'default' : 'ghost'"
              :aria-pressed="tab === key" @click="tab = key; load()">{{ label(key) }}</Button>
          </div>
          <form class="flex flex-wrap items-center gap-2" @submit.prevent="load()">
            <Input v-model="userId" class="w-44" type="text" inputmode="numeric" pattern="[1-9][0-9]*"
              :aria-label="label(tab === 'bindings' ? 'inviter' : 'user')" :placeholder="label(tab === 'bindings' ? 'inviter' : 'user')" />
            <Button type="submit" variant="outline" size="sm">{{ t('admin.common.search') }}</Button>
            <Button type="button" variant="ghost" size="sm" @click="userId = ''; review = false; load()">{{ t('admin.common.reset') }}</Button>
          </form>
        </div>
        <div v-if="tab === 'accounts'" class="flex flex-wrap items-center gap-3 px-5 pb-4 text-xs">
          <Switch id="review-referrals" :model-value="review" @update:model-value="value => { review = value; load() }" />
          <label for="review-referrals">{{ label('review') }}</label>
          <span class="text-muted-foreground">{{ label('reviewHint') }}</span>
        </div>
        <Table class="whitespace-nowrap border-t text-sm tabular-nums">
          <TableHeader class="bg-muted/40">
            <TableRow><TableHead v-for="key in columns[tab]" :key="key" class="px-4">{{ label(key) }}</TableHead></TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="loading || !pagination.total">
              <TableCell :colspan="columns[tab].length" class="py-12 text-center text-muted-foreground">
                {{ loading ? t('admin.common.loading') : label('empty') }}
              </TableCell>
            </TableRow>
            <template v-else-if="tab === 'accounts'">
              <TableRow v-for="a in accounts" :key="a.user_id" class="[&>td]:px-4">
                <TableCell>#{{ a.user_id }}</TableCell><TableCell class="font-mono">{{ a.code }}</TableCell>
                <TableCell class="font-medium">{{ a.available }}</TableCell><TableCell>{{ a.pending }}</TableCell>
                <TableCell>{{ a.locked }}</TableCell><TableCell :class="a.debt > 0 && 'text-destructive'">{{ a.debt }}</TableCell>
                <TableCell>{{ a.recent_invites }} / {{ a.recent_reversals }}</TableCell>
                <TableCell>
                  <span :class="a.frozen && 'text-destructive'">{{ label(a.frozen ? 'frozen' : 'active') }}</span>
                  <Button v-if="canFreeze" variant="outline" size="sm" class="ml-3" @click="selected = a; reason = ''">
                    {{ label(a.frozen ? 'unfreeze' : 'freeze') }}
                  </Button>
                  <p v-if="a.reason" class="mt-1 max-w-xs whitespace-normal break-words text-xs text-muted-foreground">{{ a.reason }}</p>
                </TableCell>
              </TableRow>
            </template>
            <template v-else-if="tab === 'bindings'">
              <TableRow v-for="b in bindings" :key="b.invitee_id" class="[&>td]:px-4">
                <TableCell>#{{ b.inviter_id }}</TableCell><TableCell>#{{ b.invitee_id }}</TableCell>
                <TableCell>{{ formatDate(b.created_at) }}</TableCell><TableCell>{{ b.skipped_at ? label('skipped') : b.order_id || '—' }}</TableCell>
                <TableCell>{{ b.order_id ? (b.total_cents / 100).toFixed(2) : '—' }}</TableCell>
                <TableCell>{{ b.reward_percent }}%</TableCell><TableCell>{{ b.coins }}</TableCell>
                <TableCell>{{ b.coins ? formatDate(b.settled_at || b.available_at) : '—' }}
                  <span v-if="b.coins && !b.settled_at" class="text-muted-foreground">{{ label('pending') }}</span>
                </TableCell>
              </TableRow>
            </template>
            <template v-else>
              <TableRow v-for="e in entries" :key="e.id" class="[&>td]:px-4">
                <TableCell>{{ formatDate(e.created_at) }}</TableCell><TableCell>#{{ e.user_id }}</TableCell>
                <TableCell>{{ e.order_id || '—' }}</TableCell><TableCell>{{ label(e.kind) }}</TableCell>
                <TableCell>{{ e.coins }}</TableCell><TableCell>{{ e.available_after }}</TableCell>
                <TableCell>{{ e.pending_after }}</TableCell><TableCell>{{ e.locked_after }}</TableCell><TableCell>{{ e.debt_after }}</TableCell>
                <TableCell class="max-w-xs whitespace-normal break-words">{{ e.admin_id ? '#' + e.admin_id : '' }} {{ e.reason || '—' }}</TableCell>
              </TableRow>
            </template>
          </TableBody>
        </Table>
        <ListPagination :page="pagination.page" :total-page="pagination.total_page" :total="pagination.total" @change-page="load" />
      </div>
      <Dialog :open="!!selected" @update:open="value => { if (!value && !saving) selected = undefined }">
        <DialogScrollContent v-if="selected" class="max-w-md">
          <DialogHeader><DialogTitle>{{ label(selected.frozen ? 'unfreeze' : 'freeze') }} · #{{ selected.user_id }}</DialogTitle></DialogHeader>
          <p class="text-sm text-muted-foreground">{{ label('freezeHint') }}</p>
          <Textarea v-model="reason" maxlength="300" :placeholder="label('reason')" :aria-label="label('reason')" />
          <div class="flex justify-end gap-2">
            <Button variant="outline" :disabled="saving" @click="selected = undefined">{{ t('admin.common.cancel') }}</Button>
            <Button :disabled="saving || !reason.trim()" @click="changeFrozen">{{ t('admin.common.confirm') }}</Button>
          </div>
        </DialogScrollContent>
      </Dialog>
    </div>
  </ComplianceGuardWrapper>
</template>
