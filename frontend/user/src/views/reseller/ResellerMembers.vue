<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Contact, RotateCw } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { resellerAPI, type ResellerManagementSnapshotData } from '../../api'
import ResellerSectionHeader from '../../components/reseller-console/ResellerSectionHeader.vue'
import ResellerCopyButton from '../../components/reseller-console/ResellerCopyButton.vue'
import ResellerLookupForm from '../../components/reseller-console/ResellerLookupForm.vue'
import { formatResellerConsoleDate } from '../../utils/resellerConsole'
import { resellerRegistrationLink } from '../../composables/reseller/useResellerProfile'

const { t } = useI18n()
const props = defineProps<{ compact?: boolean }>()
const profile = ref<ResellerManagementSnapshotData>()
const email = ref('')
const appliedEmail = ref('')
const members = ref<{ email: string; created_at: string }[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const loading = ref(false)
const failed = ref(false)
const links = computed(() => [
  { kind: 'signup', url: resellerRegistrationLink(profile.value) },
  { kind: 'apply', url: resellerRegistrationLink(profile.value, true) },
].filter(link => link.url))

async function load(next: number, query = appliedEmail.value) {
  if (loading.value) return
  appliedEmail.value = query
  loading.value = true
  failed.value = false
  try {
    const { data } = await resellerAPI.members(next, props.compact ? 5 : 20, query)
    members.value = data.data
    total.value = data.pagination.total
    pages.value = data.pagination.total_page || 1
    page.value = next
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void load(1)
  if (props.compact) return
  void resellerAPI.managementProfile().then(res => { profile.value = res.data.data }).catch(() => { profile.value = undefined })
})
</script>

<template>
  <div class="space-y-5">
    <ResellerSectionHeader v-if="!compact" :title="t('resellerConsole.members.title')" :description="t('resellerConsole.members.description')">
      <template #actions>
        <Button variant="outline" size="sm" :disabled="loading" @click="load(1)">
          <RotateCw class="h-4 w-4" />{{ t('orders.filters.refresh') }}
        </Button>
      </template>
    </ResellerSectionHeader>
    <Card v-if="links.length" class="divide-y px-5">
      <div v-for="{ kind, url } in links" :key="kind" class="flex flex-wrap items-center justify-between gap-3 py-4">
        <div class="min-w-0">
          <h3 class="text-sm font-semibold">{{ t('resellerConsole.members.' + kind) }}</h3>
          <p class="mt-1 break-all text-xs text-muted-foreground">{{ url }}</p>
        </div>
        <ResellerCopyButton :value="url" />
      </div>
    </Card>
    <div :class="compact ? 'min-w-0' : 'min-w-0 rounded-xl border bg-card p-5 shadow-sm'">
      <ResellerLookupForm
        v-model="email" type="email" class="mb-4" :loading="loading"
        :placeholder="t('resellerConsole.members.search')" @search="load(1, email.trim())"
      />
      <p v-if="failed" role="alert" class="text-sm text-destructive">{{ t('personalCenter.common.loadFailed') }}</p>
      <p v-else-if="loading" role="status" class="text-sm text-muted-foreground">{{ t('resellerConsole.common.loading') }}</p>
      <template v-else>
        <h2 class="flex items-center gap-2 text-base font-semibold"><Contact class="h-5 w-5" />{{ t('resellerConsole.members.total', { count: total }) }}</h2>
        <p v-if="!members.length" class="py-10 text-center text-sm text-muted-foreground">{{ t(appliedEmail ? 'resellerConsole.common.noFilterResult' : 'resellerConsole.members.empty') }}</p>
        <table v-else class="mt-4 w-full table-fixed text-left text-sm">
          <thead class="text-xs text-muted-foreground">
            <tr><th class="pb-3">{{ t('resellerConsole.members.email') }}</th><th class="pb-3 text-right">{{ t('resellerConsole.members.date') }}</th></tr>
          </thead>
          <tbody>
            <tr v-for="(member, i) in members" :key="i" class="border-t">
              <td class="break-all py-3 pr-2">{{ member.email || '—' }}</td>
              <td class="py-3 text-right text-xs tabular-nums text-muted-foreground">{{ formatResellerConsoleDate(member.created_at) }}</td>
            </tr>
          </tbody>
        </table>
        <div v-if="pages > 1" class="mt-4 flex items-center justify-end gap-3 text-sm">
          <Button size="sm" variant="outline" :disabled="page <= 1" @click="load(page - 1)">{{ t('orders.prevPage') }}</Button>
          {{ page }} / {{ pages }}
          <Button size="sm" variant="outline" :disabled="page >= pages" @click="load(page + 1)">{{ t('orders.nextPage') }}</Button>
        </div>
      </template>
    </div>
  </div>
</template>
