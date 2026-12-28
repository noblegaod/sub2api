<template>
  <section class="change-log">
    <div v-if="timeline" class="mb-1 flex flex-wrap items-center gap-2">
      <Icon name="swap" size="sm"/>
      <strong>{{ m('changeLog') }}</strong>
      <span>{{ m('between') }} {{ directory.summary.switches }} · {{ m('retryChange') }} {{ directory.summary.retry_switches }}</span>
    </div>
    <div :class="{'max-h-56 overflow-auto':timeline}">
      <div v-for="(event,i) in changes" :key="event.id+':'+i" class="change-item">
        <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
          <time v-if="timeline">{{ new Date(event.at).toLocaleString() }}</time>
          <b>{{ m(event.kind) }}</b>
          <span v-for="(ref,index) in [event.from,event.to]" :key="index" class="inline-flex min-w-0 max-w-full items-center gap-1">
            <Icon v-if="index" name="arrowRight" size="sm" class="shrink-0"/>
            <button class="min-w-0 break-all text-left font-semibold underline decoration-dotted underline-offset-2" :title="m('copyAccount')+' · '+accountID(ref)"
              @click="copyToClipboard(accountID(ref))">{{accountName(ref,directory)}}</button>
            <span class="shrink-0">#{{index?event.to_channel:event.from_channel}}</span>
          </span>
          <span class="basis-full">{{reason(event)}}</span>
        </div>
        <button v-if="timeline" class="link shrink-0" @click="$emit('locate', event.id)">{{m('locateChange')}} <Icon name="chevronRight" size="xs"/></button>
      </div>
    </div>
  </section>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import type { SessionChange, SessionPage } from '@/api/admin/userSessions'
import { accountName, accountID } from './sessionAccounts'

const props=defineProps<{changes:SessionChange[]; directory:SessionPage; timeline?:boolean}>()
defineEmits<{locate:[id:string]}>()
const {copyToClipboard}=useClipboard()
const {t}=useI18n()
const m=(k:string)=>t('admin.userSessions.'+k)
const retries=computed(()=>new Set(props.changes.filter(e=>e.kind!=='between').map(e=>e.id)))
function reason(event:SessionChange) {
  const code=event.status
  if(event.kind==='between'){
    const path=event.from_channel===event.to_channel ? m('sameChannel') : m('differentChannel')
    if(code) return path+' · '+m('channelFailure')+' HTTP '+code
    return path+' · '+m(retries.value.has(event.id)?'seeRetry':'causeUnknown')
  }
  if(!code) return m('noRetryStatus')
  const hint=code===429?'limited':code===401?'authFailed':code===403?'forbidden':
    code===408||code===504?'timedOut':code>=500?'upstreamFailed':''
  return m('lastAttempt')+' HTTP '+code+(hint?' · '+m(hint):'')
}
</script>
<style scoped>
.change-log { @apply min-w-0 rounded-xl border border-amber-200 bg-amber-50 px-4 py-2 text-xs leading-5 text-amber-900 dark:border-amber-800 dark:bg-amber-900/20 dark:text-amber-200; }
.change-item { @apply flex flex-wrap items-center gap-x-4 gap-y-1 py-1.5; }
.change-item + .change-item { @apply border-t border-amber-200/70 dark:border-amber-800; }
</style>
