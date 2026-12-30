<template>
  <section class="card p-4">
    <div class="flex items-center justify-between gap-2">
      <span class="flex items-center gap-1.5 text-xs font-medium text-gray-500 dark:text-gray-400">
        {{ t('admin.accountLifecycle.detail.cards.errorBreakdown') }}
        <NewFeatureBadge compact :notice-id="NEW_FEATURE_NOTICES.upstreamTrace" :user-id="auth.user?.id" />
      </span>
      <button type="button" class="inline-flex items-center gap-1 text-xs font-semibold text-primary-700 hover:underline disabled:text-gray-400 dark:text-primary-300"
        :disabled="!detail.summary.error_total" @click="open('all', t('common.all'), detail.summary.error_total)">
        {{ detail.summary.error_total.toLocaleString() }}
        <Icon v-if="detail.summary.error_total" name="chevronRight" size="xs" />
      </button>
    </div>
    <div class="mt-3 grid grid-cols-3 gap-2">
      <button v-for="item in items" :key="item.bucket" type="button" :disabled="!item.count"
        :class="['rounded-lg px-1 py-1.5 text-center focus-visible:ring-2 focus-visible:ring-primary-500',
          item.count ? item.color + ' hover:ring-1 hover:ring-current' : 'bg-gray-100/70 text-gray-400 dark:bg-dark-700/60 dark:text-gray-500']"
        :aria-label="t('admin.ops.trace.view', { label: item.label, count: item.count })"
        :data-bucket="item.bucket" @click="open(item.bucket, item.label, item.count)">
        <span class="block text-[11px] font-medium">{{ item.label }}</span>
        <span class="inline-flex items-center gap-0.5 text-sm font-bold">
          {{ item.count.toLocaleString() }} <Icon v-if="item.count" name="chevronRight" size="xs" />
        </span>
      </button>
    </div>
  </section>
  <OpsErrorDetailsModal v-if="scope" :show="true" time-range="custom" error-type="upstream" :lifecycle="scope"
    @update:show="scope = null" @open-error-detail="errorId = $event" />
  <OpsErrorDetailModal v-if="errorId" :show="true" :error-id="errorId" error-type="upstream" back-to-list
    @update:show="errorId = null" @back="errorId = null" />
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountLifecycleDetailResponse } from '@/api/admin/accountLifecycle'
import type { LifecycleErrorScope } from '@/api/admin/ops'
import Icon from '@/components/icons/Icon.vue'
import NewFeatureBadge from '@/components/common/NewFeatureBadge.vue'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
import { useAuthStore } from '@/stores/auth'

const OpsErrorDetailsModal = defineAsyncComponent(() => import('@/views/admin/ops/components/OpsErrorDetailsModal.vue'))
const OpsErrorDetailModal = defineAsyncComponent(() => import('@/views/admin/ops/components/OpsErrorDetailModal.vue'))
const props = defineProps<{ detail: AccountLifecycleDetailResponse }>()
const auth = useAuthStore()
const { t } = useI18n()
const scope = ref<LifecycleErrorScope | null>(null)
const errorId = ref<number | null>(null)

const items = computed(() => {
  const s = props.detail.summary
  return [
    { bucket: '403', label: '403', count: s.error_403, color: 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300' },
    { bucket: '503', label: '503/529', count: s.error_503, color: 'bg-orange-100 text-orange-700 dark:bg-orange-900/40 dark:text-orange-300' },
    { bucket: '401', label: '401', count: s.error_401, color: 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300' },
    { bucket: '429', label: '429', count: s.error_429, color: 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300' },
    { bucket: '5xx', label: '5xx', count: s.error_5xx, color: 'bg-purple-100 text-purple-700 dark:bg-purple-900/40 dark:text-purple-300' },
    { bucket: 'other', label: t('admin.ops.errorDetails.statusCodeOther'), count: s.error_other, color: 'bg-gray-200 text-gray-800 dark:bg-dark-600 dark:text-gray-200' }
  ] as const
})

function open(bucket: LifecycleErrorScope['bucket'], label: string, count: number) {
  const { profile, start_date, end_date, range } = props.detail
  scope.value = {
    accountId: profile.account_id, accountName: profile.account_name, bucket, label, count,
    start: start_date, end: end_date, lifetime: range === 'all'
  }
}
</script>
