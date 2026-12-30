<template>
  <section class="min-w-0 space-y-3 border-t border-gray-100 pt-4 md:border-l md:border-t-0 md:pl-6 md:pt-0 dark:border-dark-700">
    <div class="flex items-center justify-between gap-2">
      <h4 class="flex items-center gap-2 text-sm font-semibold text-gray-900 dark:text-white">
        <Icon name="users" size="md" class="text-primary-600" />
        {{ t('admin.users.provision.groups') }}
        <NewFeatureBadge :notice-id="NEW_FEATURE_NOTICES.createUserSubscriptions" :user-id="auth.user?.id" />
      </h4>
      <span v-if="subscriptions.length" class="text-xs font-medium text-primary-700 dark:text-primary-300">
        {{ t('common.selectedCount', { count: subscriptions.length }) }}
      </span>
    </div>
    <p class="text-xs leading-relaxed text-gray-500 dark:text-dark-300">{{ t('admin.users.provision.hint') }}</p>
    <p v-if="loading" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
    <div v-else-if="failed" role="alert" class="flex items-center justify-between gap-2 text-sm text-red-600">
      {{ t('admin.users.provision.loadFailed') }}
      <button type="button" class="btn btn-secondary btn-sm" @click="$emit('retry')">{{ t('common.retry') }}</button>
    </div>
    <template v-else>
      <div class="overflow-hidden rounded-xl border border-gray-200 dark:border-dark-600">
        <div v-if="plans.length > 5" class="flex items-center gap-2 border-b border-gray-100 px-3 dark:border-dark-600">
          <Icon name="search" size="sm" class="shrink-0 text-gray-400" />
          <input v-model.trim="query" type="search" class="h-10 min-w-0 flex-1 border-0 bg-transparent p-0 text-sm focus:ring-0"
            :aria-label="t('admin.users.provision.search')" :placeholder="t('admin.users.provision.search')" @keydown.enter.prevent />
        </div>
        <div class="max-h-[15.25rem] divide-y divide-gray-100 overflow-y-auto dark:divide-dark-700">
          <div v-for="group in visible" :key="group.id"
            class="flex min-h-12 items-center gap-2 px-3 py-1.5"
            :class="byId.has(group.id) ? 'bg-primary-50/70 dark:bg-primary-900/20' : 'hover:bg-gray-50 dark:hover:bg-dark-700'">
            <label class="flex min-w-0 flex-1 cursor-pointer items-center gap-2 py-1">
              <input type="checkbox" :checked="byId.has(group.id)" :value="group.id" :aria-label="group.name"
                class="h-4 w-4 shrink-0 rounded border-gray-300 accent-primary-600 focus:ring-primary-500"
                @change="toggle(group.id)" />
              <span class="min-w-0 text-sm font-medium text-gray-800 [overflow-wrap:anywhere] dark:text-gray-100">
                {{ group.name }} <span class="text-xs font-normal text-gray-400">#{{ group.id }}</span>
              </span>
            </label>
            <div v-if="byId.has(group.id)" class="flex shrink-0 items-center gap-1.5">
              <input type="number" min="1" max="36500" step="1" required
                class="input !w-[5.25rem] !px-2 !py-1 text-right tabular-nums"
                :aria-label="t('admin.users.provision.duration', { name: group.name })"
                :value="byId.get(group.id)?.validity_days" @input="setDays(group.id, $event)" />
              <span class="text-xs text-gray-600 dark:text-gray-300">{{ t('admin.users.provision.days') }}</span>
            </div>
            <span v-else class="shrink-0 text-xs text-gray-400">{{ group.platform }}</span>
          </div>
          <p v-if="!visible.length" class="px-4 py-6 text-center text-sm text-gray-500">
            {{ plans.length ? t('admin.users.provision.noMatch') : t('admin.users.provision.noPlans') }}
          </p>
        </div>
      </div>
      <details v-if="exclusive.length" class="text-sm">
        <summary class="cursor-pointer font-medium text-gray-700 dark:text-gray-200">
          {{ t('admin.users.provision.exclusive') }}
          <span v-if="allowed.length" class="ml-2 text-primary-600">{{ allowed.length }}</span>
        </summary>
        <div class="mt-2">
          <GroupSelector v-model="allowed" :groups="exclusive" :label="t('admin.users.provision.standard')" />
        </div>
      </details>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import type { DefaultSubscriptionSetting } from '@/api/admin/settings'
import type { AdminGroup } from '@/types'
import GroupSelector from '@/components/common/GroupSelector.vue'
import NewFeatureBadge from '@/components/common/NewFeatureBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'

const props = defineProps<{ groups: AdminGroup[]; loading: boolean; failed: boolean }>()
defineEmits<{ retry: [] }>()
const subscriptions = defineModel<DefaultSubscriptionSetting[]>('subscriptions', { required: true })
const allowed = defineModel<number[]>('allowed', { required: true })
const { t } = useI18n()
const auth = useAuthStore()
const query = ref('')
const plans = computed(() => props.groups.filter(g => g.status === 'active' && g.subscription_type === 'subscription'))
const exclusive = computed(() => props.groups.filter(g => g.status === 'active' && g.subscription_type === 'standard' && g.is_exclusive))
const byId = computed(() => new Map(subscriptions.value.map(item => [item.group_id, item])))
const visible = computed(() => {
  const needle = query.value.toLowerCase()
  return plans.value.filter(g => byId.value.has(g.id) || (g.name + ' #' + g.id).toLowerCase().includes(needle))
})

function toggle(id: number) {
  subscriptions.value = byId.value.has(id)
    ? subscriptions.value.filter(item => item.group_id !== id)
    : [...subscriptions.value, { group_id: id, validity_days: 30 }]
}

function setDays(id: number, event: Event) {
  const days = (event.target as HTMLInputElement).valueAsNumber
  subscriptions.value = subscriptions.value.map(item =>
    item.group_id === id ? { group_id: id, validity_days: days } : item
  )
}
</script>
