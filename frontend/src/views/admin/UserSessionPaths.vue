<template>
  <div class="ss-trace route-panel">
    <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
      <strong>{{ m('path') }}</strong>
      <span class="ss-muted">{{ m('channel') }} {{ group.channels?.length || 0 }} · {{ m('account') }} {{ group.accounts?.length || 0 }}</span>
      <button class="link ml-auto text-xs" @click="$emit('collapse')">{{ m('collapse') }} <Icon name="chevronUp" size="xs"/></button>
    </div>
    <div v-for="p in group.paths" :key="[p.channel,p.account,p.state,p.cpr].join(':')" class="route-item">
      <div class="min-w-0">
        <RouterLink v-if="p.channel" class="link" target="_blank" :to="{path:'/admin/account-monitor',query:{account_id:p.channel}}">
          {{ p.cpr ? 'CPR ' : '' }}#{{ p.channel }} <Icon name="externalLink" size="xs"/>
        </RouterLink>
        <small>{{ directory.channels[p.channel] || '—' }}</small>
      </div>
      <Icon name="arrowRight" size="sm" class="route-arrow text-slate-400"/>
      <div class="min-w-0">
        <template v-if="p.account">
          <a v-if="cprLink(p.account)" :href="cprLink(p.account)" class="link" target="_blank" rel="noopener noreferrer">
            {{ accountName(p.account,directory) }} <Icon name="externalLink" size="xs"/>
          </a>
          <strong v-else class="font-medium">{{ accountName(p.account,directory) }}</strong>
          <button class="ss-copy-ref" :title="m('copyAccount')" :aria-label="m('copyAccount')+' '+accountID(p.account)" @click="copyToClipboard(accountID(p.account))">
            <span>{{ accountID(p.account) }}</span><Icon name="copy" size="xs" class="shrink-0"/>
          </button>
        </template>
        <span v-else class="ss-muted">{{ m(p.state || 'unknownRoute') }}</span>
      </div>
      <div class="route-count">
        <b>{{ p.requests.toLocaleString() }}</b> {{ m('times') }}
        <small>{{ m('recent') }} {{ new Date(p.latest).toLocaleString() }}</small>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { SessionGroup } from '@/api/admin/userSessions'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { accountID, accountName, cprLink, type SessionDirectory } from './sessionAccounts'

defineProps<{ group: SessionGroup; directory: SessionDirectory }>()
defineEmits<{ collapse: [] }>()
const { t } = useI18n()
const m = (key: string) => t('admin.userSessions.' + key)
const { copyToClipboard } = useClipboard()
</script>

<style scoped>
.route-panel { @apply rounded-xl border border-teal-100 bg-white px-4 py-3 dark:border-dark-600 dark:bg-dark-900; }
.route-item { @apply mt-2 grid items-center gap-x-4 gap-y-2 border-t border-slate-100 pt-2 dark:border-dark-700; grid-template-columns: minmax(0,1fr) auto minmax(0,2fr) auto; }
.route-count { @apply text-right tabular-nums; }
@container (max-width: 650px) {
  .route-item { grid-template-columns: 1fr; }
  .route-arrow { display:none; }
  .route-count { @apply flex flex-wrap items-center gap-1 text-left; }
}
</style>
