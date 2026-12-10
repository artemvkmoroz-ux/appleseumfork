<script setup lang="ts">
import { computed, nextTick, ref, useId, useTemplateRef, watch } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import {
  mergeAliases,
  sameStringList,
  sameStringSet,
  sortTagsByWeight,
} from '../api/storeDomain.ts'
import { compareIsoTimestamps, compareVersionStrings } from '../api/storeSort.ts'
import type { Bundle, Category, Tag, Version } from '../api/types.ts'
import { countrySelectOptions } from '../i18n/countries.ts'
import { bytes, formatCountry, formatVersionBuild, purchaseDate } from '../i18n/format.ts'
import { language, localizedText, t } from '../i18n/index.ts'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import ClientDataTable from '../components/ClientDataTable.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import StoreAliasEditor from '../components/StoreAliasEditor.vue'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreCategoryPickerDialog from './StoreCategoryPickerDialog.vue'
import StorePickerField from './StorePickerField.vue'
import StoreTagPickerDialog from './StoreTagPickerDialog.vue'
import './storeAdmin.css'

const props = defineProps<{ bundle: Bundle }>()
const emit = defineEmits<{ close: [] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')
const busy = computed(() => store.busy.value)

const formId = useId()
const nameInputRef = useTemplateRef<HTMLInputElement>('nameInputRef')
const tableRef = useTemplateRef<{
  selected: Set<string>
  setSelected: (ids: Iterable<string>) => void
  closeMenu: () => void
  reset: () => void
}>('tableRef')

const name = ref('')
const editingName = ref(false)
const nameDraft = ref('')
const productId = ref('')
const country = ref('')
const selectedCategories = ref<string[]>([])
const selectedTags = ref<string[]>([])
const aliases = ref<string[]>([])
const aliasDraft = ref('')
const categoryPickerOpen = ref(false)
const tagPickerOpen = ref(false)
const deleteTargets = ref<Version[]>([])
const deleteBundleConfirmOpen = ref(false)

function resetDrafts(bundle: Bundle) {
  name.value = bundle.name
  editingName.value = false
  nameDraft.value = ''
  productId.value = bundle.productId ?? ''
  country.value = (bundle.country ?? '').trim().toLowerCase()
  selectedCategories.value = [...(bundle.categories ?? [])]
  selectedTags.value = [...(bundle.tags ?? [])]
  aliases.value = [...(bundle.aliases ?? [])]
  aliasDraft.value = ''
  deleteTargets.value = []
  deleteBundleConfirmOpen.value = false
  categoryPickerOpen.value = false
  tagPickerOpen.value = false
}

watch(
  () => props.bundle.id,
  () => {
    resetDrafts(props.bundle)
    tableRef.value?.reset()
  },
  { immediate: true },
)

const productOptions = computed(() => [
  { value: '', label: t.value.storeBundleProductNone },
  ...store.products.value.map((p) => ({
    value: p.id,
    label: p.country ? `${p.name} (${formatCountry(p.country)})` : p.name,
  })),
])

const productSummary = computed(
  () => productOptions.value.find((opt) => opt.value === productId.value)?.label ?? '',
)

const resolvedCategories = computed(() =>
  selectedCategories.value
    .map((id) => store.categoryById.value.get(id))
    .filter((item): item is Category => Boolean(item)),
)

const resolvedTags = computed(() =>
  sortTagsByWeight(
    selectedTags.value
      .map((id) => store.tagById.value.get(id))
      .filter((item): item is Tag => Boolean(item)),
    (tag) => localizedText(tag.name),
  ),
)

const countryOptions = computed(() =>
  countrySelectOptions(language.value, t.value.storeCountryUnspecified, country.value),
)

const mergedAliases = computed(() => mergeAliases(aliases.value, aliasDraft.value))
const effectiveName = computed(() =>
  editingName.value ? nameDraft.value.trim() : name.value.trim(),
)

const hasChanges = computed(() => {
  const cleanName = effectiveName.value
  return (
    cleanName !== props.bundle.name ||
    productId.value !== (props.bundle.productId ?? '') ||
    country.value !== (props.bundle.country ?? '').trim().toLowerCase() ||
    !sameStringSet(selectedCategories.value, props.bundle.categories ?? []) ||
    !sameStringSet(selectedTags.value, props.bundle.tags ?? []) ||
    !sameStringList(mergedAliases.value, props.bundle.aliases ?? [])
  )
})

const canSave = computed(() => Boolean(!busy.value && effectiveName.value && hasChanges.value))

async function startEditName() {
  if (busy.value) return
  nameDraft.value = name.value
  editingName.value = true
  await nextTick()
  nameInputRef.value?.focus()
  nameInputRef.value?.select()
}

function cancelEditName() {
  editingName.value = false
  nameDraft.value = ''
}

function confirmEditName() {
  const nextName = nameDraft.value.trim()
  if (!nextName) return
  name.value = nextName
  editingName.value = false
}

async function submit() {
  if (!canSave.value) return
  const updated = await store.updateBundle(props.bundle.id, {
    productId: productId.value,
    name: effectiveName.value,
    country: country.value,
    categories: [...selectedCategories.value],
    tags: [...selectedTags.value],
    aliases: [...mergedAliases.value],
  })
  if (updated) emit('close')
}

function isDraft(ver: Version) {
  return store.draftPathSet.value.has(ver.file.path)
}

const columns = computed<TableColumn[]>(() => [
  { key: 'releasedAt', label: t.value.storeColVersion, class: 'ver-col-version' },
  { key: 'minOs', label: t.value.storeColMinOs, class: 'ver-col-os' },
  { key: 'size', label: t.value.storeColSize, class: 'ver-col-size' },
  { key: 'cdHash', label: t.value.storeColBuildHash, class: 'ver-col-hash' },
  { key: 'status', label: t.value.storeColStatus, class: 'ver-col-status' },
])

function filterVersion(ver: Version, q: SearchQuery): boolean {
  return matchesSearch(
    [
      ver.version,
      ver.build,
      ver.releasedAt ? purchaseDate(ver.releasedAt) : '',
      ver.minOs,
      ver.cdHash,
      isDraft(ver) ? t.value.storeBadgeDraft : t.value.storeBadgePublished,
    ],
    q,
  )
}

function sortVersion(a: Version, b: Version, sortKey: string, dir: 1 | -1): number {
  if (sortKey === 'releasedAt') {
    return (
      compareIsoTimestamps(a.releasedAt, b.releasedAt, dir) ||
      compareVersionStrings(a.version, b.version) * dir ||
      compareVersionStrings(a.build, b.build) * dir ||
      a.cdHash.localeCompare(b.cdHash) * dir
    )
  }
  let cmp = 0
  if (sortKey === 'size') cmp = a.file.size - b.file.size
  else if (sortKey === 'minOs') {
    cmp = (a.minOs || '').localeCompare(b.minOs || '', undefined, { numeric: true })
  } else if (sortKey === 'cdHash') cmp = a.cdHash.localeCompare(b.cdHash)
  else if (sortKey === 'status') cmp = Number(isDraft(b)) - Number(isDraft(a))
  return (cmp || a.cdHash.localeCompare(b.cdHash)) * dir
}

const draftDeleteCount = computed(() => deleteTargets.value.filter((ver) => isDraft(ver)).length)
const publishedDeleteCount = computed(() => deleteTargets.value.length - draftDeleteCount.value)
const bundleDraftCount = computed(() => props.bundle.versions.filter((ver) => isDraft(ver)).length)
const bundlePublishedCount = computed(() => props.bundle.versions.length - bundleDraftCount.value)

function askDeleteSelected(selected: Set<string>) {
  if (!selected.size) return
  tableRef.value?.closeMenu()
  deleteTargets.value = props.bundle.versions.filter((ver) => selected.has(ver.cdHash))
}

async function confirmDelete() {
  if (!deleteTargets.value.length || busy.value) return
  const bundleId = props.bundle.id
  const targets = [...deleteTargets.value]
  for (const ver of targets) {
    const next = await store.removeVersion(bundleId, ver.cdHash)
    if (!next) return
    deleteTargets.value = deleteTargets.value.filter((item) => item.cdHash !== ver.cdHash)
  }
  tableRef.value?.setSelected([])
  deleteTargets.value = []
}

async function confirmDeleteBundle() {
  if (busy.value) return
  if (await store.deleteBundle(props.bundle.id)) {
    deleteBundleConfirmOpen.value = false
    emit('close')
  }
}
</script>

<template>
  <Modal
    :title="t.storeVersionsTitle(bundle.name)"
    wide
    :dismissible="!busy"
    @close="$emit('close')"
  >
    <div class="store-admin-dialog versions-dialog">
      <div class="versions-app-head">
        <StoreEntityIcon :owner="owner" :repo="repo" :icon="bundle.icon" size="md" />
        <div class="versions-app-meta">
          <div class="versions-app-title">
            <form v-if="editingName" class="name-edit-form" @submit.prevent="confirmEditName">
              <input
                ref="nameInputRef"
                v-model="nameDraft"
                type="text"
                :placeholder="t.storeAppNamePlaceholder"
                :aria-label="t.storeAppNamePlaceholder"
                :disabled="busy"
                @keydown.esc.stop.prevent="cancelEditName"
              />
              <button
                type="submit"
                class="icon-button"
                :disabled="busy || !nameDraft.trim()"
                :aria-label="t.storeSave"
                :title="t.storeSave"
              >
                <Icon name="check" :size="16" />
              </button>
              <button
                type="button"
                class="icon-button"
                :disabled="busy"
                :aria-label="t.cancel"
                :title="t.cancel"
                @click="cancelEditName"
              >
                <Icon name="close" :size="16" />
              </button>
            </form>
            <template v-else>
              <strong>{{ name }}</strong>
              <button
                type="button"
                class="icon-button versions-name-edit-button"
                :disabled="busy"
                :aria-label="t.storeEditAppName"
                :title="t.storeEditAppName"
                @click="startEditName"
              >
                <Icon name="edit" :size="16" />
              </button>
            </template>
          </div>
          <div class="versions-app-sub">
            <code class="mono">{{ bundle.id }}</code>
            <span v-if="bundle.appStoreId">App ID {{ bundle.appStoreId }}</span>
            <span v-if="bundle.developerName">{{ bundle.developerName }}</span>
          </div>
        </div>
        <button
          type="button"
          class="danger versions-delete-btn"
          :disabled="busy"
          @click="deleteBundleConfirmOpen = true"
        >
          <Icon name="trash" :size="18" />
          {{ t.storeDeleteBundle }}
        </button>
      </div>

      <section class="store-admin-meta-card">
        <div class="meta-top-grid">
          <div class="store-admin-field">
            <label :for="formId + '-product'">{{ t.storeBundleProductLabel }}</label>
            <ChoiceSelect
              :id="formId + '-product'"
              v-model="productId"
              :label="t.storeBundleProductLabel"
              :options="productOptions"
              :summary="productSummary"
              :disabled="busy"
            />
          </div>
          <div class="store-admin-field">
            <label :for="formId + '-country'">{{ t.storeBundleCountryLabel }}</label>
            <ChoiceSelect
              :id="formId + '-country'"
              v-model="country"
              :label="t.storeBundleCountryLabel"
              :options="countryOptions"
              clear-value=""
              :width="320"
              :disabled="busy"
            />
          </div>
        </div>

        <div class="meta-pickers-grid">
          <StorePickerField
            :label="t.storeBundleCategoriesLabel"
            kind="categories"
            :items="resolvedCategories"
            :disabled="busy || (!store.categories.value.length && !selectedCategories.length)"
            @open="categoryPickerOpen = true"
          />
          <StorePickerField
            :label="t.storeBundleTagsLabel"
            kind="tags"
            :items="resolvedTags"
            :disabled="busy || (!store.tags.value.length && !selectedTags.length)"
            @open="tagPickerOpen = true"
          />
        </div>

        <StoreAliasEditor
          v-model:aliases="aliases"
          v-model:draft="aliasDraft"
          :label="t.storeAliasesSection"
          :placeholder="t.storeAliasAddPlaceholder"
          :button-label="t.storeAliasAddButton"
          :disabled="busy"
        />
      </section>

      <ClientDataTable
        ref="tableRef"
        :items="bundle.versions"
        :get-id="(ver) => ver.cdHash"
        :get-row-label="(ver) => ver.version"
        :columns="columns"
        page-size-key="storeAppVersions"
        :search-label="t.storeVersionsSearch"
        :empty-text="t.storeEmptyApps"
        :empty-search-text="t.emptySearch"
        :filter="filterVersion"
        :sort-by="sortVersion"
        default-sort="releasedAt"
        default-direction="desc"
        dense
        :disabled="busy"
      >
        <template #toolbar="{ selected }">
          <button
            type="button"
            class="danger"
            :disabled="busy || !selected.size"
            :aria-label="t.storeRemoveVersion"
            :title="t.storeRemoveVersion"
            @click="askDeleteSelected(selected)"
          >
            <Icon name="trash" :size="18" />
            <span>{{ t.storeRemoveVersion }}</span>
            <span v-if="selected.size">({{ t.itemCount(selected.size) }})</span>
          </button>
        </template>

        <template #row="{ item: ver }">
          <td class="app-cell ver-col-version">
            <div>
              <strong class="ver-primary-date">
                {{
                  ver.releasedAt
                    ? purchaseDate(ver.releasedAt)
                    : formatVersionBuild(ver.version, ver.build)
                }}
              </strong>
              <span v-if="ver.releasedAt" class="app-meta tabular">
                {{ formatVersionBuild(ver.version, ver.build) }}
              </span>
              <span class="mobile-only app-meta">
                <template v-if="ver.minOs">{{ t.storeMinOs(ver.minOs) }},</template>
                {{ bytes(ver.file.size) }}, {{ ver.cdHash.slice(0, 7) }},
                {{ isDraft(ver) ? t.storeBadgeDraft : t.storeBadgePublished }}
              </span>
            </div>
          </td>
          <td class="detail-cell ver-col-os">
            {{ ver.minOs ? t.storeMinOs(ver.minOs) : t.noValue }}
          </td>
          <td class="detail-cell ver-col-size">{{ bytes(ver.file.size) }}</td>
          <td class="detail-cell ver-col-hash">
            <code class="mono" :title="`${t.storeBuildHash}: ${ver.cdHash}`">
              {{ ver.cdHash.slice(0, 7) }}
            </code>
          </td>
          <td class="detail-cell ver-col-status">
            <span class="badge" :class="isDraft(ver) ? 'warning' : ''">
              {{ isDraft(ver) ? t.storeBadgeDraft : t.storeBadgePublished }}
            </span>
          </td>
        </template>
      </ClientDataTable>

      <div class="modal-actions store-admin-dialog-actions">
        <button type="button" :disabled="busy" @click="$emit('close')">
          {{ t.cancel }}
        </button>
        <button type="button" class="primary" :disabled="!canSave" @click="submit">
          <Icon name="check" :size="18" />
          {{ t.storeSave }}
        </button>
      </div>
    </div>

    <ConfirmDialog
      v-if="deleteTargets.length"
      :title="t.storeRemoveVersionsConfirmTitle(deleteTargets.length)"
      :action="t.storeRemoveVersion"
      tone="danger"
      icon="trash"
      :busy="busy"
      @close="deleteTargets = []"
      @confirm="confirmDelete"
    >
      <p>{{ t.storeRemoveVersionsConfirmText(draftDeleteCount, publishedDeleteCount) }}</p>
      <p v-for="ver in deleteTargets" :key="ver.cdHash" class="mono">
        {{ formatVersionBuild(ver.version, ver.build) }} — {{ ver.cdHash.slice(0, 7) }}
      </p>
    </ConfirmDialog>

    <ConfirmDialog
      v-if="deleteBundleConfirmOpen"
      :title="t.storeDeleteBundlesConfirmTitle(1)"
      :action="t.storeDeleteBundle"
      tone="danger"
      icon="trash"
      :busy="busy"
      @close="deleteBundleConfirmOpen = false"
      @confirm="confirmDeleteBundle"
    >
      <p>{{ t.storeDeleteBundlesConfirmText(bundleDraftCount, bundlePublishedCount) }}</p>
      <p>
        <strong>{{ bundle.name }}</strong>
        <span class="mono">({{ bundle.id }})</span>
      </p>
    </ConfirmDialog>

    <StoreCategoryPickerDialog
      v-if="categoryPickerOpen"
      :selected-ids="selectedCategories"
      @close="categoryPickerOpen = false"
      @confirm="(ids) => ((selectedCategories = ids), (categoryPickerOpen = false))"
    />

    <StoreTagPickerDialog
      v-if="tagPickerOpen"
      :selected-ids="selectedTags"
      @close="tagPickerOpen = false"
      @confirm="(ids) => ((selectedTags = ids), (tagPickerOpen = false))"
    />
  </Modal>
</template>

<style scoped>
.versions-app-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--s3);
  padding: var(--s3);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
  background: var(--soft);
}
.versions-delete-btn {
  margin-left: auto;
  flex-shrink: 0;
}
.versions-app-meta {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: var(--s1);
}
.versions-app-title {
  display: flex;
  align-items: center;
  gap: var(--s2);
  flex-wrap: wrap;
}
.versions-name-edit-button {
  min-height: 28px;
  min-width: 28px;
  padding: 4px;
}
.name-edit-form {
  display: inline-flex;
  align-items: center;
  gap: var(--s1);
  flex: 1 1 220px;
  margin-top: 0;
}
.name-edit-form input {
  flex: 1;
  min-width: 140px;
  height: var(--control);
  margin-top: 0;
  padding: var(--s2) var(--s3);
  border-radius: var(--r2);
}
.meta-top-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 260px);
  gap: var(--s2) var(--s3);
  align-items: end;
}
.store-admin-field :deep(.select-trigger) {
  width: 100%;
}
.versions-app-sub {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
  color: var(--muted);
  font-size: var(--xs);
}
.versions-dialog :deep(th:nth-child(2)) {
  width: auto;
}
.ver-primary-date {
  font-variant-numeric: tabular-nums;
}
.versions-dialog :deep(th.ver-col-os) {
  width: 12%;
}
.versions-dialog :deep(th.ver-col-size) {
  width: 14%;
}
.versions-dialog :deep(th.ver-col-hash) {
  width: 14%;
}
.versions-dialog :deep(th.ver-col-status) {
  width: 16%;
}
.ver-col-status .badge {
  white-space: nowrap;
}
@media (max-width: 600px) {
  .meta-top-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .ver-col-os,
  .ver-col-size,
  .ver-col-hash,
  .ver-col-status {
    display: none;
  }
}
</style>
