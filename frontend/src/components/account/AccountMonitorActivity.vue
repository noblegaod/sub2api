<template>
  <RouterLink v-if="account.activity || account.health" :to="{path:'/admin/user-sessions',query:{account_id:account.id}}"
    class="mt-1 flex flex-wrap gap-x-2 gap-y-1 text-[11px] tabular-nums text-gray-600 hover:text-primary-700 dark:text-dark-300 dark:hover:text-primary-400"
    :title="t('admin.accountMonitor.observed')" @click.stop>
    <span v-if="account.activity" class="whitespace-nowrap">{{ t('admin.accountMonitor.sessionCount') }} <b>{{ account.activity.sessions ?? '—' }}</b> · 5m</span>
    <span v-if="account.activity && !hideRpm" class="whitespace-nowrap">RPM <b>{{ account.activity.rpm }}</b></span>
    <span v-if="account.health" class="basis-full space-y-0.5" :title="t('admin.accountMonitor.healthHint')">
      <span class="block">{{ t('admin.accountMonitor.health') }}
        <b v-if="account.health.samples >= 10" :class="account.health.failures * 2 >= account.health.samples ? 'text-rose-600 dark:text-rose-400' : account.health.failures * 5 >= account.health.samples ? 'text-amber-600' : 'text-emerald-600'">{{ account.health.score }} / 100</b>
        <span v-else>{{ t('admin.accountMonitor.tooFew') }}</span>
      </span>
      <span>{{ t('admin.accountMonitor.failedTurns') }} {{ account.health.failures }}/{{ account.health.samples }}</span>
    </span>
  </RouterLink>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { MonitorAccount } from '@/api/admin/accountMonitor'
defineProps<{ account: MonitorAccount; hideRpm?: boolean }>()
const { t } = useI18n()
</script>
