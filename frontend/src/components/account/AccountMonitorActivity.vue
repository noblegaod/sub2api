<template>
  <RouterLink v-if="account.activity" :to="{path:'/admin/user-sessions',query:{account_id:account.id}}"
    class="mt-1 flex flex-wrap gap-x-2 gap-y-1 text-[11px] tabular-nums text-gray-600 hover:text-primary-700 dark:text-dark-300 dark:hover:text-primary-400"
    :title="t('admin.accountMonitor.observed')" @click.stop>
    <span class="whitespace-nowrap">{{ t('admin.accountMonitor.sessionCount') }} <b>{{ account.activity.sessions ?? '—' }}</b> · 5m</span>
    <span v-if="!hideRpm" class="whitespace-nowrap">RPM <b>{{ account.activity.rpm }}</b></span>
  </RouterLink>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { MonitorAccount } from '@/api/admin/accountMonitor'
defineProps<{ account: MonitorAccount; hideRpm?: boolean }>()
const { t } = useI18n()
</script>
