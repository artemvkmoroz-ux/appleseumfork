<script setup lang="ts">
import { tagColorClass } from '../api/tagColors.ts'
import type { LocalizedText, TagColor } from '../api/types.ts'
import { localizedText, t } from '../i18n/index.ts'
import Icon from '../components/Icon.vue'

withDefaults(
  defineProps<{
    label: string
    kind: 'categories' | 'tags'
    items: readonly { id: string; name: LocalizedText; color?: TagColor }[]
    disabled?: boolean
    max?: number
  }>(),
  {
    disabled: false,
    max: 3,
  },
)
defineEmits<{ open: [] }>()
</script>

<template>
  <div class="store-admin-field">
    <span class="store-admin-field-label picker-field-label">{{ label }}</span>
    <button type="button" class="meta-picker-trigger" :disabled="disabled" @click="$emit('open')">
      <span v-if="items.length" :class="kind === 'tags' ? 'store-tag-list' : 'meta-chips-wrap'">
        <span
          v-for="item in items.slice(0, max)"
          :key="item.id"
          class="badge"
          :class="kind === 'tags' ? ['store-tag-badge', tagColorClass(item.color)] : undefined"
        >
          {{ localizedText(item.name) }}
        </span>
        <span v-if="items.length > max" class="muted meta-more-text">
          {{ t.andMore(items.length - max) }}
        </span>
      </span>
      <span v-else class="muted meta-empty-text">{{ t.storeTagEmptyCell }}</span>
      <Icon name="edit" :size="14" class="meta-picker-icon" />
    </button>
  </div>
</template>

<style scoped>
.picker-field-label {
  font-size: var(--sm);
  font-weight: var(--medium);
  color: var(--text);
}
.meta-picker-trigger {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s2);
  width: 100%;
  min-height: var(--control);
  padding: var(--s2) var(--s3);
  border: 1px solid var(--line);
  border-radius: var(--r2);
  background: var(--surface);
  text-align: left;
  cursor: pointer;
}
.meta-picker-trigger:not(:disabled):hover {
  border-color: var(--accent);
}
.meta-chips-wrap {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s1);
}
.meta-picker-trigger .store-tag-list {
  align-items: center;
}
.meta-more-text {
  font-size: var(--xs);
}
.meta-empty-text {
  font-size: var(--sm);
}
.meta-picker-icon {
  flex-shrink: 0;
  color: var(--muted);
}
</style>
