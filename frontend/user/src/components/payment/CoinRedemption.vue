<template>
  <label v-if="offer" class="mt-3 flex cursor-pointer items-center gap-3 rounded-xl border bg-secondary/60 px-3 py-3">
    <Coins class="size-5 shrink-0 text-primary" aria-hidden="true" />
    <span class="min-w-0 flex-1 text-sm">
      <span class="block font-semibold">{{ t('referral.apply', { count: offer.used || offer.max }) }}</span>
      <span class="mt-0.5 block text-xs text-muted-foreground" aria-live="polite">
        {{ t('referral.offer', { available: offer.available, amount: centsToAmount(offer.used || offer.max) }) }}
      </span>
    </span>
    <Checkbox v-model="selected" class="bg-card" :disabled="disabled" />
  </label>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Coins } from 'lucide-vue-next'
import { Checkbox } from '@/components/ui/checkbox'
import { centsToAmount } from '@/utils/money'

defineProps<{ offer: { available: number; used: number; max: number } | null; disabled: boolean }>()
const selected = defineModel<boolean>({ required: true })
const { t } = useI18n()
</script>
