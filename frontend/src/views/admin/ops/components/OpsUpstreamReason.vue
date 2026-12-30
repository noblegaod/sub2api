<template>
  <div v-if="trace" :class="detail
    ? 'rounded-xl border border-amber-200 bg-amber-50 p-4 dark:border-amber-800 dark:bg-amber-950/25'
    : 'w-64 max-w-[65vw] space-y-1.5'">
    <div class="flex flex-wrap items-center gap-1.5 text-xs">
      <span v-if="trace.cpr" class="rounded bg-primary-100 px-1.5 py-0.5 font-semibold text-primary-800 dark:bg-primary-900/50 dark:text-primary-200">
        CPR #{{ row.account_id }}
      </span>
      <span class="font-mono font-medium text-red-600 dark:text-red-300">{{ row.status_code || '—' }}</span>
      <code v-if="trace.code" class="break-all text-gray-600 dark:text-gray-300">{{ trace.code }}</code>
      <button v-if="!detail && (trace.repeat_count ?? 0) > 1" type="button"
        class="rounded-md bg-amber-100 px-2 py-1 font-semibold text-amber-900 hover:underline dark:bg-amber-800/40 dark:text-amber-200"
        @click.stop="$emit('expand')">
        {{ t('admin.ops.trace.expand', { count: trace.repeat_count }) }} →
      </button>
    </div>
    <component :is="detail ? 'div' : 'button'" :type="detail ? undefined : 'button'"
      class="block w-full break-words text-left text-sm font-medium text-gray-800 dark:text-gray-100"
      :class="detail ? 'mt-2' : 'line-clamp-2 hover:text-primary-600 hover:underline'"
      :title="reason" @click.stop="!detail && $emit('open')">
      {{ reason }}
    </component>
    <template v-if="detail">
      <p v-if="trace.diagnosis" class="mt-2 text-sm text-amber-900 dark:text-amber-100">
        {{ t('admin.ops.trace.tips.' + trace.diagnosis) }}
      </p>
      <p v-if="trace.attempts" class="mt-2 text-xs text-gray-600 dark:text-gray-300">
        {{ t('admin.ops.trace.attempts', { count: trace.attempts }) }}
      </p>
      <div v-if="trace.cpr && row.account_id" class="mt-2 flex flex-wrap gap-3 text-xs font-medium text-primary-700 dark:text-primary-300">
        <a :href="'/admin/accounts?monitor_edit=' + row.account_id" target="_blank" rel="noopener" class="hover:underline">
          {{ t('admin.ops.trace.channel') }} ↗
        </a>
        <a v-if="row.user_id" :href="'/admin/user-sessions?user_id=' + row.user_id + '&account_id=' + row.account_id"
          target="_blank" rel="noopener" class="hover:underline">{{ t('admin.userSessions.title') }} ↗</a>
      </div>
      <div v-if="ids.length" class="mt-2 flex flex-wrap items-center gap-2 text-xs">
        {{ t('admin.ops.trace.requestId') }}
        <button v-for="id in ids" :key="id" type="button"
          class="inline-flex min-w-0 items-center gap-1 break-all rounded bg-white px-2 py-1 font-mono text-primary-700 hover:underline dark:bg-dark-800 dark:text-primary-300"
          @click="copyToClipboard(id)">
          {{ id }} <Icon name="copy" size="xs" class="shrink-0" />
        </button>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { OpsErrorDetail, OpsErrorLog } from '@/api/admin/ops'
import { useClipboard } from '@/composables/useClipboard'
import Icon from '@/components/icons/Icon.vue'
import { parseUpstreamEvents } from '../utils/errorDetailResponse'

const props = defineProps<{ row: OpsErrorLog; detail?: OpsErrorDetail }>()
defineEmits<{ expand: []; open: [] }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const trace = computed(() => props.row.upstream_trace)
const reason = computed(() => {
  const info = trace.value
  if (info?.diagnosis) return t('admin.ops.trace.causes.' + info.diagnosis)
  return info?.reason || props.row.message || '—'
})
const ids = computed(() => {
  const events = parseUpstreamEvents(props.detail?.upstream_errors)
  return [...new Set(events.map(event => event.upstream_request_id)
    .filter((id): id is string => typeof id === 'string' && id.trim().length > 0))]
})
</script>
