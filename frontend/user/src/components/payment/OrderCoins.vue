<template>
  <div v-if="order.coins_used > 0" class="rounded-xl bg-secondary/70 p-3.5 text-sm tabular-nums">
    <div class="text-xs text-muted-foreground">{{ t('referral.applied', { count: order.coins_used }) }}</div>
    <div class="mt-1 font-semibold text-foreground">−{{ centsToAmount(order.coins_used) }} {{ order.currency }}</div>
    <div v-if="order.status === 'canceled'" class="mt-1 text-xs text-muted-foreground">{{ t('referral.released') }}</div>
    <div v-else-if="order.coins_refunded" class="mt-1 text-xs text-muted-foreground">
      {{ t('referral.returned', { count: order.coins_refunded }) }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { centsToAmount } from '@/utils/money'

defineProps<{ order: { currency: string; coins_used: number; coins_refunded?: number; status?: string } }>()
const { t } = useI18n()
</script>
