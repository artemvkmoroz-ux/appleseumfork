<script setup lang="ts">
import { computed, ref } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import { tagColorClass } from '../api/tagColors.ts'
import type { Tag } from '../api/types.ts'
import { allLocalizedValues, localizedText, t } from '../i18n/index.ts'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import { formatAliasesPreview, formatNamesPreview } from './storeAdminHelpers.ts'
import StoreCrudSection from './StoreCrudSection.vue'
import StoreTagEditDialog from './StoreTagEditDialog.vue'

interface TagRow {
  tag: Tag
  name: string
  usageCount: number
  appsPreview: string
  searchTerms: string[]
}

const store = useStoreAdminContext()

const editorOpen = ref(false)
const editingId = ref<string | null>(null)

const rows = computed<TagRow[]>(() =>
  store.tags.value.map((tag) => {
    const prods = store.productsByTagId.value.get(tag.id) ?? []
    const buns = store.bundlesByTagId.value.get(tag.id) ?? []
    const memberNames = [...prods.map((p) => p.name), ...buns.map((b) => b.name || b.id)]
    return {
      tag,
      name: localizedText(tag.name),
      usageCount: memberNames.length,
      appsPreview: formatNamesPreview(memberNames),
      searchTerms: [
        ...allLocalizedValues(tag.name),
        ...(tag.aliases ?? []),
        ...prods.flatMap((p) => [p.name, ...(p.aliases ?? [])]),
        ...buns.flatMap((b) => [b.id, b.name, ...(b.aliases ?? [])]),
      ],
    }
  }),
)

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColTagName, class: 'tag-col-name' },
  { key: 'weight', label: t.value.storeColTagWeight, class: 'tag-col-weight' },
  { key: 'apps', label: t.value.storeColUsage, class: 'tag-col-apps' },
  { key: 'aliases', label: t.value.storeColAliases, class: 'tag-col-aliases' },
])

const editingTag = computed(() =>
  editingId.value ? (store.tagById.value.get(editingId.value) ?? null) : null,
)

function filterRow(row: TagRow, q: SearchQuery): boolean {
  return matchesSearch(row.searchTerms, q)
}

function sortRow(a: TagRow, b: TagRow, sortKey: string, dir: 1 | -1): number {
  let cmp = 0
  if (sortKey === 'weight') cmp = (a.tag.weight ?? 0) - (b.tag.weight ?? 0)
  else if (sortKey === 'apps') cmp = a.usageCount - b.usageCount
  else if (sortKey === 'aliases') cmp = (a.tag.aliases?.length ?? 0) - (b.tag.aliases?.length ?? 0)
  else cmp = a.name.localeCompare(b.name)
  return (cmp || a.name.localeCompare(b.name)) * dir
}

function openCreate() {
  editingId.value = null
  editorOpen.value = true
}

function openEdit(id: string) {
  editingId.value = id
  editorOpen.value = true
}
</script>

<template>
  <StoreCrudSection
    panel-class="store-tags-panel"
    :items="rows"
    :get-id="(row) => row.tag.id"
    :get-row-label="(row) => row.name"
    :columns="columns"
    page-size-key="storeTags"
    :search-label="t.storeTagsSearch"
    :empty-text="t.storeTagsEmpty"
    default-sort="weight"
    default-direction="desc"
    :filter="filterRow"
    :sort-by="sortRow"
    :busy="store.busy.value"
    :create-label="t.storeCreateTagButton"
    :delete-label="t.storeDeleteTag"
    :delete-title="(count) => t.storeDeleteTagsConfirmTitle(count)"
    :delete-one="async (id) => Boolean(await store.deleteTag(id))"
    @create="openCreate"
    @edit="openEdit"
  >
    <template #row="{ item: row }">
      <td class="app-cell tag-col-name">
        <div class="store-admin-row-text">
          <span class="badge store-tag-badge" :class="tagColorClass(row.tag.color)">
            {{ row.name }}
          </span>
          <span class="mobile-only app-meta">
            {{ t.storeColTagWeight }}: {{ row.tag.weight ?? 0 }}; {{ row.appsPreview }}
          </span>
          <span v-if="row.tag.aliases?.length" class="mobile-only app-meta">
            {{ formatAliasesPreview(row.tag.aliases) }}
          </span>
        </div>
      </td>
      <td class="detail-cell tabular tag-col-weight">{{ row.tag.weight ?? 0 }}</td>
      <td class="detail-cell tag-col-apps">{{ row.appsPreview }}</td>
      <td class="detail-cell tag-col-aliases">{{ formatAliasesPreview(row.tag.aliases) }}</td>
    </template>

    <template #dialogs>
      <StoreTagEditDialog v-if="editorOpen" :tag="editingTag" @close="editorOpen = false" />
    </template>

    <template #delete-confirm="{ ids }">
      <p>{{ t.storeDeleteTagsConfirmText }}</p>
      <p v-for="id in ids" :key="id">
        <strong>{{ localizedText(store.tagById.value.get(id)?.name) || id }}</strong>
      </p>
    </template>
  </StoreCrudSection>
</template>

<style scoped>
.store-tags-panel :deep(th:nth-child(2)) {
  width: auto;
}
.store-tags-panel :deep(th.tag-col-weight) {
  width: 12%;
}
.store-tags-panel :deep(th.tag-col-apps) {
  width: 32%;
}
.store-tags-panel :deep(th.tag-col-aliases) {
  width: 24%;
}
@media (max-width: 600px) {
  .tag-col-weight,
  .tag-col-apps,
  .tag-col-aliases {
    display: none;
  }
}
</style>
