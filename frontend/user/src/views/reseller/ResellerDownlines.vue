<template>
  <div class="space-y-5">
    <ResellerSectionHeader :title="t('resellerConsole.downlines.title')" :description="t('resellerConsole.downlines.description')" />

    <Alert v-if="alert" :variant="pageAlertVariant(alert.level)" :class="pageAlertToneClass(alert.level)">
      <AlertDescription>{{ alert.message }}</AlertDescription>
    </Alert>

    <ResellerFilterBar @search="reload" @reset="resetFilters">
      <template #fields>
        <Input v-model.trim="filters.keyword" :placeholder="t('resellerConsole.downlines.search')" />
        <Select v-model="filters.status">
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{{ t('resellerConsole.orders.statusAll') }}</SelectItem>
            <SelectItem v-for="status in statusOptions" :key="status" :value="status">{{ statusLabel(status) }}</SelectItem>
          </SelectContent>
        </Select>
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
    <ResellerPageState
      v-else-if="rows.length === 0"
      :title="t('resellerConsole.downlines.empty')"
      :description="t('resellerConsole.downlines.emptyDescription')"
      :icon="UserCheck"
    />

    <template v-else>
      <ResellerRecordCard v-for="row in rows" :key="row.id">
        <template #header>
          <div class="min-w-0">
            <div class="break-all text-sm font-semibold text-foreground">{{ row.email }}</div>
            <div v-if="row.display_name" class="mt-0.5 text-xs text-muted-foreground">{{ row.display_name }}</div>
          </div>
          <ResellerStatusBadge :label="statusLabel(row.status)" :tone="statusTone(row.status)" dot />
        </template>

        <div>
          <dt class="text-muted-foreground">{{ t('resellerConsole.downlines.supplyMarkup') }}</dt>
          <dd class="mt-0.5 tabular-nums text-foreground">{{ row.supply_markup_percent }}%</dd>
        </div>
        <div>
          <dt class="text-muted-foreground">{{ t('resellerConsole.downlines.createdAt') }}</dt>
          <dd class="mt-0.5 text-foreground">{{ formatResellerConsoleDate(row.created_at) }}</dd>
        </div>
        <div class="col-span-2">
          <dt class="text-muted-foreground">{{ t('resellerConsole.downlines.domain') }}</dt>
          <dd class="mt-0.5 break-all text-foreground">{{ row.domain || t('resellerConsole.downlines.noDomain') }}</dd>
        </div>
        <p v-if="row.apply_reason" class="col-span-2 text-muted-foreground">{{ t('resellerConsole.downlines.applyReason', { reason: row.apply_reason }) }}</p>
        <p v-if="row.reject_reason" class="col-span-2 text-warning">{{ t('resellerConsole.downlines.rejectReason', { reason: row.reject_reason }) }}</p>

        <template #footer>
          <!-- 展开的操作表单 -->
          <form v-if="editor.id === row.id" class="w-full space-y-3" @submit.prevent="submit(row)">
            <template v-if="editor.mode === 'terms'">
              <div class="grid gap-3 sm:grid-cols-2">
                <div class="space-y-1">
                  <Label :for="`markup-${row.id}`" class="text-xs text-muted-foreground">{{ t('resellerConsole.downlines.supplyMarkup') }} (%)</Label>
                  <Input :id="`markup-${row.id}`" v-model.trim="editor.markup" inputmode="decimal" :disabled="saving" />
                </div>
                <div class="space-y-1">
                  <Label :for="`subdomain-${row.id}`" class="text-xs text-muted-foreground">{{ t('resellerConsole.downlines.subdomain') }}</Label>
                  <Input
                    :id="`subdomain-${row.id}`"
                    v-model.trim="editor.subdomain"
                    maxlength="63"
                    :placeholder="t('resellerConsole.downlines.subdomainPlaceholder')"
                    :disabled="saving"
                  />
                </div>
              </div>
              <p class="text-xs text-muted-foreground">{{ t('resellerConsole.downlines.supplyMarkupHelp') }}</p>
            </template>
            <template v-else>
              <p v-if="editor.mode === 'disable'" class="text-xs text-warning">{{ t('resellerConsole.downlines.disableHint') }}</p>
              <Textarea
                v-model.trim="editor.reason"
                rows="3"
                maxlength="500"
                :placeholder="t('resellerConsole.downlines.reasonPlaceholder')"
                :aria-label="t('resellerConsole.downlines.reasonPlaceholder')"
                :disabled="saving"
              />
            </template>
            <div class="flex flex-wrap justify-end gap-2">
              <Button type="button" variant="outline" size="sm" :disabled="saving" @click="closeEditor">{{ t('common.cancel') }}</Button>
              <Button type="submit" size="sm" :variant="editor.mode === 'terms' ? 'default' : 'destructive'" :disabled="saving">
                {{ submitLabel(row) }}
              </Button>
            </div>
          </form>

          <div v-else class="flex w-full flex-wrap justify-end gap-2">
            <template v-if="row.status === RESELLER_PROFILE_STATUS_PENDING_REVIEW">
              <Button type="button" variant="outline" size="sm" @click="openEditor(row, 'reject')">{{ t('resellerConsole.downlines.actions.reject') }}</Button>
              <Button type="button" size="sm" @click="openEditor(row, 'terms')">{{ t('resellerConsole.downlines.actions.review') }}</Button>
            </template>
            <template v-else-if="row.status === RESELLER_PROFILE_STATUS_ACTIVE">
              <Button type="button" variant="outline" size="sm" @click="openEditor(row, 'disable')">{{ t('resellerConsole.downlines.actions.disable') }}</Button>
              <Button type="button" size="sm" @click="openEditor(row, 'terms')">{{ t('resellerConsole.downlines.actions.edit') }}</Button>
            </template>
            <Button v-else-if="row.status === RESELLER_PROFILE_STATUS_DISABLED" type="button" size="sm" :disabled="saving" @click="restore(row)">
              {{ t('resellerConsole.downlines.actions.restore') }}
            </Button>
          </div>
        </template>
      </ResellerRecordCard>
      <ResellerPagination :page="pagination.page" :total-page="pagination.total_page" @change="(page) => load({ ...currentParams(), page })" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { AlertTriangle, UserCheck } from 'lucide-vue-next'
import { resellerAPI, type ResellerDownlineData } from '../../api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import ResellerFilterBar from '../../components/reseller-console/ResellerFilterBar.vue'
import ResellerPageState from '../../components/reseller-console/ResellerPageState.vue'
import ResellerPagination from '../../components/reseller-console/ResellerPagination.vue'
import ResellerRecordCard from '../../components/reseller-console/ResellerRecordCard.vue'
import ResellerSectionHeader from '../../components/reseller-console/ResellerSectionHeader.vue'
import ResellerStatusBadge, { type ResellerBadgeTone } from '../../components/reseller-console/ResellerStatusBadge.vue'
import { useResellerPagedList } from '../../composables/reseller/useResellerPagedList'
import {
  RESELLER_PROFILE_STATUS_ACTIVE,
  RESELLER_PROFILE_STATUS_DISABLED,
  RESELLER_PROFILE_STATUS_PENDING_REVIEW,
  RESELLER_PROFILE_STATUS_REJECTED,
} from '../../constants/reseller'
import { pageAlertToneClass, pageAlertVariant, type PageAlert } from '../../utils/alerts'
import { formatResellerConsoleDate } from '../../utils/resellerConsole'
import { getResellerProfileStatusKey } from '../../utils/resellerManagement'
import { validateResellerDefaultMarkup } from '../../utils/resellerProductSettings'

type EditorMode = 'terms' | 'reject' | 'disable'

const { t } = useI18n()
const route = useRoute()
const { loading, error, rows, pagination, load } = useResellerPagedList<ResellerDownlineData>(resellerAPI.downlines)

const statusOptions = [
  RESELLER_PROFILE_STATUS_PENDING_REVIEW,
  RESELLER_PROFILE_STATUS_ACTIVE,
  RESELLER_PROFILE_STATUS_REJECTED,
  RESELLER_PROFILE_STATUS_DISABLED,
]
const queryStatus = String(route.query.status || '')
const filters = reactive({ keyword: '', status: statusOptions.includes(queryStatus) ? queryStatus : 'all' })
const editor = reactive({ id: 0, mode: 'terms' as EditorMode, markup: '', subdomain: '', reason: '' })
const saving = ref(false)
const alert = ref<PageAlert | null>(null)

const statusLabel = (status: string) => t(`personalCenter.reseller.profileStatusMap.${getResellerProfileStatusKey(status)}`)
const statusTone = (status: string): ResellerBadgeTone => {
  if (status === RESELLER_PROFILE_STATUS_ACTIVE) return 'success'
  if (status === RESELLER_PROFILE_STATUS_PENDING_REVIEW) return 'warning'
  return 'neutral'
}
const submitLabel = (row: ResellerDownlineData) => {
  if (editor.mode === 'reject') return t('resellerConsole.downlines.actions.reject')
  if (editor.mode === 'disable') return t('resellerConsole.downlines.actions.disable')
  return row.status === RESELLER_PROFILE_STATUS_PENDING_REVIEW
    ? t('resellerConsole.downlines.actions.approve')
    : t('resellerConsole.downlines.actions.save')
}

const currentParams = () => ({
  keyword: filters.keyword || undefined,
  status: filters.status === 'all' ? undefined : filters.status,
})
const reload = () => load({ ...currentParams(), page: 1 })
const resetFilters = () => {
  Object.assign(filters, { keyword: '', status: 'all' })
  void reload()
}

const openEditor = (row: ResellerDownlineData, mode: EditorMode) => {
  alert.value = null
  Object.assign(editor, { id: row.id, mode, markup: row.supply_markup_percent, subdomain: '', reason: '' })
}
const closeEditor = () => {
  editor.id = 0
}

const errorMessage = (err: unknown) =>
  err instanceof Error && err.message ? err.message : t('personalCenter.common.saveFailed')

const saveTerms = async (row: ResellerDownlineData): Promise<PageAlert | null> => {
  const approving = row.status === RESELLER_PROFILE_STATUS_PENDING_REVIEW
  if (approving) {
    await resellerAPI.approveDownline(row.id, editor.markup)
  } else if (editor.markup !== row.supply_markup_percent) {
    await resellerAPI.updateDownlineSupplyMarkup(row.id, editor.markup)
  }
  if (!editor.subdomain) return null
  try {
    await resellerAPI.assignDownlineDomain(row.id, editor.subdomain)
  } catch (err) {
    if (!approving) throw err
    // 审核已经生效，只有域名没分配成功，不能提示成整体失败
    return { level: 'warning', message: t('resellerConsole.downlines.approvedDomainFailed', { message: errorMessage(err) }) }
  }
  return null
}

const run = async (action: () => Promise<PageAlert | null | void>) => {
  if (saving.value) return
  saving.value = true
  alert.value = null
  try {
    const warning = await action()
    closeEditor()
    alert.value = warning || { level: 'success', message: t('personalCenter.common.saveSuccess') }
    await load(currentParams())
  } catch (err) {
    alert.value = { level: 'error', message: errorMessage(err) }
  } finally {
    saving.value = false
  }
}

const submit = async (row: ResellerDownlineData) => {
  if (editor.mode === 'terms' && !validateResellerDefaultMarkup(editor.markup).ok) {
    alert.value = { level: 'error', message: t('resellerConsole.downlines.markupInvalid') }
    return
  }
  await run(async () => {
    if (editor.mode === 'terms') return saveTerms(row)
    if (editor.mode === 'reject') await resellerAPI.rejectDownline(row.id, editor.reason)
    else await resellerAPI.disableDownline(row.id, editor.reason)
  })
}

const restore = (row: ResellerDownlineData) => run(async () => {
  await resellerAPI.restoreDownline(row.id)
})

onMounted(reload)
</script>
