<template>
  <div v-if="totalPage > 1" class="flex flex-wrap items-center justify-center gap-3">
    <Button variant="outline" size="sm" :disabled="page <= 1" @click="$emit('change', page - 1)">
      {{ t('orders.prevPage') }}
    </Button>
    <span class="rounded-full border bg-card px-4 py-1.5 text-sm text-muted-foreground">
      {{ t('orders.pageInfo', { page, total: totalPage }) }}
    </span>
    <Button variant="outline" size="sm" :disabled="page >= totalPage" @click="$emit('change', page + 1)">
      {{ t('orders.nextPage') }}
    </Button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'

defineProps<{ page: number; totalPage: number }>()
defineEmits<{ (e: 'change', page: number): void }>()

const { t } = useI18n()
</script>
