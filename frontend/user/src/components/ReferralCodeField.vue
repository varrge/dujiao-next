<template>
  <FormField :label="t('referral.field')" :hint="t('referral.fieldHint')">
    <template #default="{ id, describedBy }">
      <Input
        :id="id" v-model="code" type="text" maxlength="32" autocomplete="off"
        spellcheck="false" :aria-describedby="describedBy" class="h-11"
      />
    </template>
  </FormField>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import FormField from './FormField.vue'
import { Input } from '@/components/ui/input'

const code = defineModel<string>({ required: true })
const { t } = useI18n()
</script>
