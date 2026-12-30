<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import OpsErrorLogTable from './OpsErrorLogTable.vue'
import { opsAPI, type LifecycleErrorScope, type OpsErrorListQueryParams, type OpsErrorLog } from '@/api/admin/ops'
import { buildOpsErrorTimeParams } from '../utils/opsErrorParams'

interface Props {
  show: boolean
  timeRange: string
  customStartTime?: string | null
  customEndTime?: string | null
  platform?: string
  groupId?: number | null
  errorType: 'request' | 'upstream'
  lifecycle?: LifecycleErrorScope
  resumeState?: boolean
}

const props = defineProps<Props>()
const emit = defineEmits<{
  (e: 'update:show', value: boolean): void
  (e: 'openErrorDetail', errorId: number): void
}>()

const { t } = useI18n()


const loading = ref(false)
const rows = ref<OpsErrorLog[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(10)

const q = ref('')
const statusCode = ref<number | 'other' | null>(null)
const phase = ref<string>('')
const errorOwner = ref<string>('')
const viewMode = ref<'errors' | 'excluded' | 'all'>('errors')


const modalTitle = computed(() => {
  return props.errorType === 'upstream' ? t('admin.ops.errorDetails.upstreamErrors') : t('admin.ops.errorDetails.requestErrors')
})

const statusCodeSelectOptions = computed(() => {
  const codes = [400, 401, 403, 404, 409, 422, 429, 500, 502, 503, 504, 529]
  return [
    { value: null, label: t('common.all') },
    ...codes.map((c) => ({ value: c, label: String(c) })),
    { value: 'other', label: t('admin.ops.errorDetails.statusCodeOther') || 'Other' }
  ]
})

const ownerSelectOptions = computed(() => {
  return [
    { value: '', label: t('common.all') },
    { value: 'provider', label: t('admin.ops.errorDetails.owner.provider') || 'provider' },
    { value: 'client', label: t('admin.ops.errorDetails.owner.client') || 'client' },
    { value: 'platform', label: t('admin.ops.errorDetails.owner.platform') || 'platform' }
  ]
})


const viewModeSelectOptions = computed(() => {
  return [
    { value: 'errors', label: t('admin.ops.errorDetails.viewErrors') || 'errors' },
    { value: 'excluded', label: t('admin.ops.errorDetails.viewExcluded') || 'excluded' },
    { value: 'all', label: t('common.all') }
  ]
})

const phaseSelectOptions = computed(() => {
  const options = [
    { value: '', label: t('common.all') },
    { value: 'request', label: t('admin.ops.errorDetails.phase.request') || 'request' },
    { value: 'auth', label: t('admin.ops.errorDetails.phase.auth') || 'auth' },
    { value: 'account_auth', label: t('admin.ops.errorDetails.phase.account_auth') || 'account_auth' },
    { value: 'routing', label: t('admin.ops.errorDetails.phase.routing') || 'routing' },
    { value: 'upstream', label: t('admin.ops.errorDetails.phase.upstream') || 'upstream' },
    { value: 'network', label: t('admin.ops.errorDetails.phase.network') || 'network' },
    { value: 'internal', label: t('admin.ops.errorDetails.phase.internal') || 'internal' }
  ]
  return options
})

function close() {
  emit('update:show', false)
}

const sortBy = ref('created_at')
const sortOrder = ref<'asc' | 'desc'>('desc')

const grouped = ref(true)
const repeatOf = ref<number>()
const returnPage = ref(1)
const search = ref('')
const failed = ref(false)
const isUpstream = computed(() => props.errorType === 'upstream')
let requestVersion = 0

function onSort(nextSortBy: string, nextSortOrder: 'asc' | 'desc') {
  sortBy.value = nextSortBy
  sortOrder.value = nextSortOrder
  page.value = 1
}

function expand(id: number) {
  returnPage.value = page.value
  page.value = 1
  repeatOf.value = id
}

function backToGroups() {
  repeatOf.value = undefined
  page.value = returnPage.value
}

function resetFilters() {
  q.value = ''
  search.value = ''
  statusCode.value = null
  phase.value = ''
  errorOwner.value = ''
  viewMode.value = 'errors'
  grouped.value = true
  repeatOf.value = undefined
  page.value = 1
}

const params = computed<OpsErrorListQueryParams>(() => {
  const scope = props.lifecycle
  const p: OpsErrorListQueryParams = {
    page: page.value, page_size: pageSize.value, sort_by: sortBy.value, sort_order: sortOrder.value
  }
  if (scope) {
    p.account_id = scope.accountId
    p.lifecycle_bucket = scope.bucket
    if (scope.lifetime) p.lifecycle_all = '1'
    else {
      p.start_date = scope.start
      p.end_date = scope.end
    }
  } else {
    Object.assign(p, buildOpsErrorTimeParams(props.timeRange, props.customStartTime, props.customEndTime))
    if (props.platform?.trim()) p.platform = props.platform.trim()
    if (props.groupId && props.groupId > 0) p.group_id = props.groupId
    p.view = viewMode.value
    if (statusCode.value === 'other') p.status_codes_other = '1'
    else if (typeof statusCode.value === 'number') p.status_codes = String(statusCode.value)
    if (phase.value) p.phase = phase.value
    if (errorOwner.value) p.error_owner = errorOwner.value
  }
  if (search.value) p.q = search.value
  if (isUpstream.value) {
    p.trace_mode = repeatOf.value ? 'events' : grouped.value ? 'grouped' : 'raw'
    if (repeatOf.value) p.repeat_of = repeatOf.value
  }
  return p
})

async function fetchErrorLogs() {
  const version = ++requestVersion
  loading.value = true
  failed.value = false
  try {
    const res = isUpstream.value
      ? await opsAPI.listUpstreamErrors(params.value)
      : await opsAPI.listRequestErrors(params.value)
    if (version !== requestVersion) return
    rows.value = res.items || []
    total.value = res.total || 0
  } catch {
    if (version !== requestVersion) return
    failed.value = true
    rows.value = []
    total.value = 0
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

watch(q, (value, _, onCleanup) => {
  const timer = window.setTimeout(() => { search.value = value.trim() }, 350)
  onCleanup(() => window.clearTimeout(timer))
})

watch([statusCode, phase, errorOwner, viewMode, grouped, search, () => props.lifecycle,
  () => props.timeRange, () => props.customStartTime, () => props.customEndTime,
  () => props.platform, () => props.groupId], () => {
  repeatOf.value = undefined
  page.value = 1
}, { flush: 'sync' })

watch(() => props.show, (open) => {
  if (!open) {
    requestVersion++
    return
  }
  if (props.resumeState) return
  pageSize.value = 10
  resetFilters()
}, { flush: 'sync' })

watch([() => props.show, params], ([open], [wasOpen]) => {
  if (!open || (!wasOpen && props.resumeState && !loading.value)) return
  void fetchErrorLogs()
}, { immediate: true })
</script>

<template>
  <BaseDialog :show="show" :title="modalTitle" width="full" @close="close">
    <div class="flex h-[76dvh] min-h-0 flex-col sm:h-[70dvh]">
      <div v-if="lifecycle" class="mb-3 flex flex-wrap items-center gap-x-4 gap-y-1 rounded-xl bg-primary-50 px-3 py-2 text-sm text-primary-800 dark:bg-primary-900/20 dark:text-primary-200">
        <strong class="break-all">{{ lifecycle.accountName }} · #{{ lifecycle.accountId }}</strong>
        <span>{{ lifecycle.lifetime ? t('admin.accountLifecycle.ranges.all') : lifecycle.start + ' – ' + lifecycle.end }}</span>
        <span>{{ lifecycle.label }} · {{ t('admin.ops.trace.snapshot', { count: lifecycle.count }) }}</span>
      </div>
      <div v-if="!repeatOf" class="mb-3 flex flex-wrap items-center gap-2">
        <input v-model="q" type="search" class="input min-w-0 flex-1 basis-56 !py-2 text-sm"
          :placeholder="t(isUpstream ? 'admin.ops.trace.search' : 'admin.ops.errorDetails.searchPlaceholder')" />
        <template v-if="!lifecycle">
          <div class="compact-select w-28">
            <Select :model-value="statusCode" :options="statusCodeSelectOptions" @update:model-value="statusCode = $event as any" />
          </div>
          <div v-if="!isUpstream" class="compact-select w-32">
            <Select :model-value="phase" :options="phaseSelectOptions" @update:model-value="phase = String($event ?? '')" />
          </div>
          <div v-if="!isUpstream" class="compact-select w-28">
            <Select :model-value="errorOwner" :options="ownerSelectOptions" @update:model-value="errorOwner = String($event ?? '')" />
          </div>
          <div class="compact-select w-28">
            <Select :model-value="viewMode" :options="viewModeSelectOptions" @update:model-value="viewMode = $event as any" />
          </div>
        </template>
        <label v-if="isUpstream" class="inline-flex cursor-pointer items-center gap-1.5 text-xs">
          <input v-model="grouped" type="checkbox" class="accent-primary-600" />{{ t('admin.ops.trace.merge') }}
        </label>
        <button type="button" class="btn btn-secondary btn-sm" @click="resetFilters">{{ t('common.reset') }}</button>
      </div>
      <div v-else class="mb-3">
        <button type="button" class="btn btn-secondary btn-sm" @click="backToGroups">← {{ t('admin.ops.trace.back') }}</button>
      </div>
      <div v-if="failed" class="flex items-center gap-3 p-3 text-sm text-red-600" role="alert">
        {{ t('admin.ops.trace.failed') }}
        <button type="button" class="btn btn-secondary" @click="fetchErrorLogs">{{ t('common.retry') }}</button>
      </div>
      <div v-else class="flex min-h-0 flex-1 flex-col">
        <div class="mb-2 flex flex-wrap items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
          <span v-if="isUpstream && grouped && !repeatOf">{{ t('admin.ops.trace.groups', { count: total }) }}</span>
          <span v-else>{{ t('admin.ops.errorDetails.total') }} {{ total }}</span>
          <span v-if="lifecycle && !repeatOf" class="hidden sm:inline">{{ t('admin.ops.trace.retention') }}</span>
        </div>

          <OpsErrorLogTable
            class="min-h-0 flex-1"
            summary-first
            :rows="rows"
            :total="total"
            :loading="loading"
            :page="page"
            :page-size="pageSize"
            @openErrorDetail="emit('openErrorDetail', $event)"
            @sort="onSort"
            @expand-repeats="expand"

            @update:page="page = $event"
            @update:pageSize="pageSize = $event"
          />

      </div>
    </div>
  </BaseDialog>
</template>

<style>
.compact-select .select-trigger {
  @apply py-1.5 px-3 text-xs rounded-lg;
}
</style>
