<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { PageDirection } from '../api/pagination.ts'
import { tagColorClass } from '../api/tagColors.ts'
import type { App, Tag } from '../api/types.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { t } from '../i18n/index.ts'
import DataTable from '../components/DataTable.vue'
import Icon from '../components/Icon.vue'
import ListMenu from '../components/ListMenu.vue'
import Modal from '../components/Modal.vue'
import TableRow from '../components/TableRow.vue'
import TableToolbar from '../components/TableToolbar.vue'
import type { TableColumn } from '../components/table.ts'

const maxAppsPreview = 2
const maxAliasesPreview = 3

const props = defineProps<{
  tags: Tag[]
  selectedIds: string[]
  appsByTagId: Map<string, App[]>
}>()
const emit = defineEmits<{ close: []; confirm: [tagIds: string[]] }>()

const query = ref('')
const sort = ref('weight')
const direction = ref<'asc' | 'desc'>('desc')
const pageIndex = ref(0)
const chosen = ref(new Set<string>(props.selectedIds))
const menu = ref(false)
const { limit, choosePageSize } = usePageSizing(() => 'storePickTags')

watch(
  () => props.selectedIds,
  (ids) => {
    chosen.value = new Set(ids)
  },
)

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColTagName, class: 'picker-tag-name' },
  { key: 'weight', label: t.value.storeColTagWeight, class: 'picker-tag-weight' },
  { key: 'apps', label: t.value.storeColApps, class: 'picker-tag-apps' },
  {
    key: 'aliases',
    label: t.value.storeColAliases,
    sortable: false,
    class: 'picker-tag-aliases',
  },
])

function tagApps(tagId: string): App[] {
  return props.appsByTagId.get(tagId) ?? []
}

const filtered = computed(() => {
  const needle = query.value.trim().toLowerCase()
  if (!needle) return props.tags
  return props.tags.filter((tag) => {
    const attached = tagApps(tag.id)
    return [
      tag.name,
      ...(tag.aliases ?? []),
      ...attached.map((app) => app.bundleId),
      ...attached.map((app) => app.name),
    ]
      .join(' ')
      .toLowerCase()
      .includes(needle)
  })
})

const sorted = computed(() => {
  const dir = direction.value === 'asc' ? 1 : -1
  return [...filtered.value].sort((a, b) => {
    let cmp = 0
    if (sort.value === 'weight') cmp = (a.weight ?? 0) - (b.weight ?? 0)
    else if (sort.value === 'apps') cmp = tagApps(a.id).length - tagApps(b.id).length
    else cmp = a.name.localeCompare(b.name)
    return cmp !== 0 ? cmp * dir : a.name.localeCompare(b.name)
  })
})

const pageCount = computed(() => Math.max(1, Math.ceil(sorted.value.length / limit.value)))
const pageRows = computed(() => {
  const start = pageIndex.value * limit.value
  return sorted.value.slice(start, start + limit.value)
})

const allFilteredSelected = computed(
  () => filtered.value.length > 0 && filtered.value.every((tag) => chosen.value.has(tag.id)),
)
const someFilteredSelected = computed(() => chosen.value.size > 0 && !allFilteredSelected.value)

watch(pageCount, () => {
  if (pageIndex.value >= pageCount.value) pageIndex.value = pageCount.value - 1
})

watch(query, () => {
  pageIndex.value = 0
})

function changeSort(key: string) {
  direction.value = sort.value === key && direction.value === 'asc' ? 'desc' : 'asc'
  sort.value = key
  pageIndex.value = 0
}

function toggleTag(id: string) {
  const next = new Set(chosen.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  chosen.value = next
}

function selectAll() {
  chosen.value = new Set(filtered.value.map((tag) => tag.id))
  menu.value = false
}

function clearSelection() {
  chosen.value = new Set()
  menu.value = false
}

function toggleAll() {
  if (chosen.value.size > 0) clearSelection()
  else selectAll()
}

function navigate(dir: PageDirection) {
  if (dir === 'previous' && pageIndex.value > 0) pageIndex.value -= 1
  if (dir === 'next' && pageIndex.value + 1 < pageCount.value) pageIndex.value += 1
}

function changePageSize(size: number) {
  choosePageSize(size)
  pageIndex.value = 0
}

function formatAppsPreview(tagId: string): string {
  const attached = tagApps(tagId)
  const count = t.value.itemCount(attached.length)
  if (!attached.length) return count
  const names = attached.map((app) => app.name || app.bundleId)
  const head = names.slice(0, maxAppsPreview).join(', ')
  return names.length > maxAppsPreview
    ? `${count}: ${head} ${t.value.storePreviewMore(names.length - maxAppsPreview)}`
    : `${count}: ${head}`
}

function formatAliasesPreview(aliases: string[] | undefined): string {
  if (!aliases?.length) return t.value.noValue
  const head = aliases.slice(0, maxAliasesPreview).join(', ')
  return aliases.length > maxAliasesPreview
    ? `${head} ${t.value.storePreviewMore(aliases.length - maxAliasesPreview)}`
    : head
}

function submit() {
  const ordered = [...props.tags]
    .filter((tag) => chosen.value.has(tag.id))
    .sort((a, b) => (b.weight ?? 0) - (a.weight ?? 0) || a.name.localeCompare(b.name))
    .map((tag) => tag.id)
  emit('confirm', ordered)
}
</script>

<template>
  <Modal :title="t.storePickTagTitle" wide @close="$emit('close')">
    <div class="picker-dialog">
      <DataTable
        :columns="columns"
        :sort="sort"
        :direction="direction"
        dense
        :selection="{
          checked: allFilteredSelected,
          partial: someFilteredSelected,
          disabled: !filtered.length,
        }"
        :pagination="{
          size: limit,
          total: filtered.length,
          previous: pageIndex > 0,
          next: pageIndex + 1 < pageCount,
        }"
        :empty="!filtered.length"
        :empty-text="query.trim() ? t.emptySearch : t.storePickTagEmpty"
        @sort="changeSort"
        @toggle-all="toggleAll"
        @page-size="changePageSize"
        @navigate="navigate"
      >
        <template #toolbar>
          <TableToolbar
            v-model:query="query"
            :search-label="t.storeTagsSearch"
            menu
            mobile-menu
            @menu="menu = true"
          />
        </template>

        <TableRow
          v-for="tag in pageRows"
          :key="tag.id"
          selection
          selectable
          :selected="chosen.has(tag.id)"
          :label="tag.name"
          @toggle="toggleTag(tag.id)"
        >
          <td class="app-cell picker-tag-name">
            <div>
              <span class="badge store-tag-badge" :class="tagColorClass(tag.color)">
                {{ tag.name }}
              </span>
              <span class="mobile-only app-meta">
                {{ t.storeColTagWeight }}: {{ tag.weight ?? 0 }} ·
                {{ t.itemCount(tagApps(tag.id).length) }}
                <template v-if="tag.aliases?.length">
                  ({{ formatAliasesPreview(tag.aliases) }})
                </template>
              </span>
            </div>
          </td>
          <td class="detail-cell tabular picker-tag-weight">{{ tag.weight ?? 0 }}</td>
          <td class="detail-cell picker-tag-apps" :title="formatAppsPreview(tag.id)">
            {{ formatAppsPreview(tag.id) }}
          </td>
          <td class="detail-cell picker-tag-aliases" :title="formatAliasesPreview(tag.aliases)">
            {{ formatAliasesPreview(tag.aliases) }}
          </td>
        </TableRow>
      </DataTable>

      <div class="modal-actions">
        <button v-if="chosen.size > 0" type="button" @click="clearSelection">
          {{ t.storePickTagClear }}
        </button>
        <button type="button" @click="$emit('close')">
          {{ t.close }}
        </button>
        <button type="button" class="primary" @click="submit">
          <Icon name="check" :size="18" />
          {{ t.storePickTagsApply }}
        </button>
      </div>
    </div>

    <Modal v-if="menu" :title="t.more" @close="menu = false">
      <ListMenu
        :columns="columns"
        :sort="sort"
        :direction="direction"
        error=""
        :busy="false"
        :searching="!!query.trim()"
        :rows="filtered.length"
        :selected="chosen.size"
        @sort="changeSort"
        @select-all="selectAll"
        @clear="clearSelection"
      />
    </Modal>
  </Modal>
</template>

<style scoped>
.picker-dialog {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.picker-dialog :deep(td) {
  vertical-align: middle;
}
.picker-dialog :deep(th.picker-tag-name) {
  width: 24%;
}
.picker-dialog :deep(th.picker-tag-weight) {
  width: 10%;
}
.picker-dialog :deep(th.picker-tag-apps) {
  width: 38%;
}
.picker-dialog :deep(th.picker-tag-aliases) {
  width: 22%;
}
.picker-tag-apps,
.picker-tag-aliases {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.tabular {
  font-variant-numeric: tabular-nums;
}
@media (max-width: 600px) {
  .picker-tag-weight,
  .picker-tag-apps,
  .picker-tag-aliases {
    display: none;
  }
}
</style>
