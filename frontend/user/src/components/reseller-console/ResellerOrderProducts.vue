<template>
  <ul v-if="products?.length" class="space-y-1.5 text-sm">
    <li v-for="(product, index) in products" :key="index" class="flex items-baseline gap-2">
      <div class="min-w-0 [overflow-wrap:anywhere]">
        <span class="font-medium">{{ getLocalizedText(product.title, locale) || '—' }}</span>
        <span class="block text-xs text-muted-foreground">{{ formatResellerOrderItemSkuText(product, { locale }) }}</span>
      </div>
      <span class="shrink-0 text-xs tabular-nums text-muted-foreground">× {{ product.quantity }}</span>
    </li>
  </ul>
  <span v-else class="text-muted-foreground">—</span>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ResellerOrderData } from '../../api'
import { formatResellerOrderItemSkuText } from '../../utils/resellerOrderDisplay'
import { getLocalizedText } from '../../utils/resellerSiteConfig'

defineProps<{ products: ResellerOrderData['products'] }>()
const { locale } = useI18n()
</script>
