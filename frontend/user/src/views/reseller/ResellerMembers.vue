<template>
  <div class="space-y-5">
    <ResellerSectionHeader :title="t('resellerConsole.members.title')" :description="t('resellerConsole.members.description')" />

    <ResellerPageState v-if="loading" loading :title="t('resellerConsole.common.loading')" />
    <ResellerPageState
      v-else-if="error"
      :title="t('resellerConsole.common.loadFailed')"
      :description="error !== 'error' ? error : undefined"
      :icon="AlertTriangle"
    >
      <Button type="button" variant="outline" size="sm" @click="load()">{{ t('resellerConsole.common.retry') }}</Button>
    </ResellerPageState>
    <ResellerPageState v-else-if="rows.length === 0" :title="t('resellerConsole.members.empty')" :icon="Users" />

    <template v-else>
      <ResellerDataTable>
        <TableHeader>
          <TableRow class="bg-muted/50">
            <TableHead class="px-4">{{ t('resellerConsole.members.email') }}</TableHead>
            <TableHead class="px-4">{{ t('resellerConsole.members.name') }}</TableHead>
            <TableHead class="px-4">{{ t('resellerConsole.members.createdAt') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="(row, i) in rows" :key="i">
            <TableCell class="px-4 py-3 text-foreground">{{ row.email }}</TableCell>
            <TableCell class="px-4 py-3 text-foreground">{{ row.display_name || '-' }}</TableCell>
            <TableCell class="px-4 py-3 text-xs text-muted-foreground">{{ formatResellerConsoleDate(row.created_at) }}</TableCell>
          </TableRow>
        </TableBody>
      </ResellerDataTable>
      <ResellerPagination :page="pagination.page" :total-page="pagination.total_page" @change="(page) => load({ page })" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Users } from 'lucide-vue-next'
import { resellerAPI, type ResellerMemberData } from '../../api'
import { Button } from '@/components/ui/button'
import { TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import ResellerDataTable from '../../components/reseller-console/ResellerDataTable.vue'
import ResellerPageState from '../../components/reseller-console/ResellerPageState.vue'
import ResellerPagination from '../../components/reseller-console/ResellerPagination.vue'
import ResellerSectionHeader from '../../components/reseller-console/ResellerSectionHeader.vue'
import { useResellerPagedList } from '../../composables/reseller/useResellerPagedList'
import { formatResellerConsoleDate } from '../../utils/resellerConsole'

const { t } = useI18n()
const { loading, error, rows, pagination, load } = useResellerPagedList<ResellerMemberData>(resellerAPI.members)

onMounted(() => load())
</script>
