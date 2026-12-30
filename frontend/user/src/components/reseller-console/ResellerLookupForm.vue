<template>
  <form class="flex flex-wrap items-center gap-2" @submit.prevent="emit('search')">
    <Input
      v-model="value"
      :type="type"
      :aria-label="placeholder"
      :placeholder="placeholder"
      :maxlength="254"
      class="min-w-44 flex-1"
    />
    <Button type="submit" size="sm" :disabled="loading">
      <Search class="h-4 w-4" />{{ t('orders.filters.search') }}
    </Button>
    <Button type="button" variant="outline" size="sm" :disabled="loading" @click="reset">
      {{ t('resellerConsole.common.reset') }}
    </Button>
  </form>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Search } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const { t } = useI18n()
const value = defineModel<string>({ required: true })
defineProps<{ type: 'email' | 'search'; placeholder: string; loading: boolean }>()
const emit = defineEmits<{ search: [] }>()

function reset() {
  value.value = ''
  emit('search')
}
</script>
