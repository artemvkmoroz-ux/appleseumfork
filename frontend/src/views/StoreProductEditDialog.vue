<script setup lang="ts">
import { computed, ref, useId, useTemplateRef, watch } from 'vue'
import { encodeIconPng } from '../platform/image.ts'
import {
  mergeAliases,
  sameStringList,
  sameStringSet,
  sortTagsByWeight,
} from '../api/storeDomain.ts'
import type { Bundle, Category, Product, Tag } from '../api/types.ts'
import { countrySelectOptions } from '../i18n/countries.ts'
import { language, localizedText, t } from '../i18n/index.ts'
import { useAlive } from '../composables/lifetime.ts'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import StoreAliasEditor from '../components/StoreAliasEditor.vue'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreAppPickerDialog from './StoreAppPickerDialog.vue'
import StoreCategoryPickerDialog from './StoreCategoryPickerDialog.vue'
import StoreMemberBundlesTable from './StoreMemberBundlesTable.vue'
import StorePickerField from './StorePickerField.vue'
import StoreTagPickerDialog from './StoreTagPickerDialog.vue'
import './storeAdmin.css'

const maxIconDim = 512

const props = defineProps<{ product: Product | null }>()
const emit = defineEmits<{ close: [] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')
const busy = computed(() => store.busy.value)
const attachedBundles = computed(() =>
  props.product ? (store.bundlesByProductId.value.get(props.product.id) ?? []) : [],
)

const alive = useAlive()
const formId = useId()
const iconInput = useTemplateRef<HTMLInputElement>('iconInput')
const name = ref('')
const icon = ref('')
const pendingIconBlob = ref<Blob | null>(null)
const pendingIconUrl = ref('')
const country = ref('')
const aliases = ref<string[]>([])
const aliasDraft = ref('')
const selectedCategories = ref<string[]>([])
const selectedTags = ref<string[]>([])
const selectedBundles = ref<string[]>([])
const iconError = ref('')
const categoryPickerOpen = ref(false)
const tagPickerOpen = ref(false)
const bundlePickerOpen = ref(false)
const deleteConfirmOpen = ref(false)

const isEdit = computed(() => props.product !== null)

function clearPendingIcon() {
  pendingIconUrl.value = ''
  pendingIconBlob.value = null
}

watch(
  () => props.product,
  (next, prev) => {
    if (prev && !next) {
      if (!deleteConfirmOpen.value) emit('close')
      return
    }
    clearPendingIcon()
    if (next) {
      name.value = next.name
      icon.value = next.icon
      country.value = (next.country ?? '').trim().toLowerCase()
      aliases.value = [...(next.aliases ?? [])]
      selectedCategories.value = [...(next.categories ?? [])]
      selectedTags.value = [...(next.tags ?? [])]
      selectedBundles.value = (store.bundlesByProductId.value.get(next.id) ?? []).map((b) => b.id)
    } else {
      name.value = ''
      icon.value = ''
      country.value = ''
      aliases.value = []
      selectedCategories.value = []
      selectedTags.value = []
      selectedBundles.value = []
    }
    aliasDraft.value = ''
    iconError.value = ''
  },
  { immediate: true },
)

const pickerCandidates = computed(() => {
  const chosen = new Set(selectedBundles.value)
  return store.bundles.value.filter((bundle) => !chosen.has(bundle.id))
})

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

const resolvedBundles = computed(() =>
  selectedBundles.value
    .map((id) => store.bundleById.value.get(id))
    .filter((item): item is Bundle => Boolean(item)),
)

const countryOptions = computed(() =>
  countrySelectOptions(language.value, t.value.storeCountryUnspecified, country.value),
)

const mergedAliases = computed(() => mergeAliases(aliases.value, aliasDraft.value))

const hasChanges = computed(() => {
  if (!props.product) return true
  const prod = props.product
  return (
    name.value.trim() !== prod.name ||
    Boolean(pendingIconBlob.value) ||
    icon.value !== prod.icon ||
    country.value.trim().toLowerCase() !== (prod.country ?? '').trim().toLowerCase() ||
    !sameStringSet(selectedCategories.value, prod.categories ?? []) ||
    !sameStringSet(selectedTags.value, prod.tags ?? []) ||
    !sameStringSet(
      selectedBundles.value,
      attachedBundles.value.map((b) => b.id),
    ) ||
    !sameStringList(mergedAliases.value, prod.aliases ?? [])
  )
})

const canSave = computed(() => Boolean(!busy.value && name.value.trim() && hasChanges.value))

function removeBundles(bundleIds: string[]) {
  const drop = new Set(bundleIds)
  selectedBundles.value = selectedBundles.value.filter((id) => !drop.has(id))
}

function onPickedBundles(bundleIds: string[]) {
  bundlePickerOpen.value = false
  if (!bundleIds.length) return
  selectedBundles.value = [...new Set([...selectedBundles.value, ...bundleIds])]
}

async function onIconFileSelected(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  iconError.value = ''
  try {
    const { blob, dataUrl } = await encodeIconPng(file, maxIconDim)
    if (!alive()) return
    clearPendingIcon()
    pendingIconBlob.value = blob
    pendingIconUrl.value = dataUrl
  } catch {
    if (alive()) iconError.value = t.value.storeProductIconInvalid
  }
}

function clearIcon() {
  clearPendingIcon()
  icon.value = ''
  iconError.value = ''
}

async function submit() {
  if (!canSave.value) return
  let nextIcon = icon.value
  if (pendingIconBlob.value) {
    const uploaded = await store.uploadIcon(pendingIconBlob.value)
    if (!alive() || !uploaded?.icon) return
    nextIcon = uploaded.icon
    icon.value = uploaded.icon
    clearPendingIcon()
  }
  if (
    await store.saveProduct({
      id: props.product?.id ?? '',
      name: name.value.trim(),
      aliases: [...mergedAliases.value],
      icon: nextIcon,
      country: country.value.trim().toLowerCase(),
      categories: [...selectedCategories.value],
      tags: [...selectedTags.value],
      bundles: [...selectedBundles.value],
    })
  ) {
    emit('close')
  }
}

async function confirmDelete() {
  if (!props.product || busy.value) return
  if (await store.deleteProduct(props.product.id)) {
    deleteConfirmOpen.value = false
    emit('close')
  }
}
</script>

<template>
  <Modal
    :title="product ? t.storeEditProductTitle(product.name) : t.storeCreateProductTitle"
    wide
    :dismissible="!busy"
    @close="$emit('close')"
  >
    <div class="store-admin-dialog">
      <div class="product-head-card">
        <StoreEntityIcon
          :owner="owner"
          :repo="repo"
          :icon="pendingIconUrl ? '' : icon"
          :src="pendingIconUrl"
          size="lg"
        />
        <div class="product-head-meta">
          <div class="icon-actions">
            <input
              ref="iconInput"
              type="file"
              hidden
              accept="image/png,image/jpeg,image/webp"
              @change="onIconFileSelected"
            />
            <button type="button" :disabled="busy" @click="iconInput?.click()">
              <Icon name="upload" :size="16" />
              {{ t.storeProductIconUpload }}
            </button>
            <button v-if="pendingIconUrl || icon" type="button" :disabled="busy" @click="clearIcon">
              {{ t.storeProductIconClear }}
            </button>
          </div>
          <span v-if="isEdit" class="muted product-head-sub">
            {{ t.storeProductBundlesLabel }}: {{ t.itemCount(selectedBundles.length) }}
          </span>
        </div>
        <button
          v-if="isEdit && product"
          type="button"
          class="danger product-delete-btn"
          :disabled="busy"
          @click="deleteConfirmOpen = true"
        >
          <Icon name="trash" :size="18" />
          {{ t.storeDeleteProduct }}
        </button>
      </div>
      <div v-if="iconError" class="notice" role="alert">{{ iconError }}</div>

      <section class="store-admin-meta-card">
        <div class="product-top-grid">
          <div class="store-admin-field">
            <label :for="formId + '-name'">{{ t.storeProductNameLabel }}</label>
            <input
              :id="formId + '-name'"
              v-model="name"
              type="text"
              :placeholder="t.storeProductNamePlaceholder"
              :disabled="busy"
              @keydown.enter.prevent="submit"
            />
          </div>
          <div class="store-admin-field">
            <label :for="formId + '-country'">{{ t.storeProductCountryLabel }}</label>
            <ChoiceSelect
              :id="formId + '-country'"
              v-model="country"
              :label="t.storeProductCountryLabel"
              :options="countryOptions"
              clear-value=""
              :width="320"
              :disabled="busy"
            />
          </div>
        </div>

        <div class="meta-pickers-grid">
          <StorePickerField
            :label="t.storeProductCategoriesLabel"
            kind="categories"
            :items="resolvedCategories"
            :disabled="busy || (!store.categories.value.length && !selectedCategories.length)"
            @open="categoryPickerOpen = true"
          />
          <StorePickerField
            :label="t.storeProductTagsLabel"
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

      <section class="members-section">
        <h4>{{ t.storeProductBundlesLabel }} {{ t.countInParens(selectedBundles.length) }}</h4>
        <StoreMemberBundlesTable
          :bundles="resolvedBundles"
          :show-product="false"
          :empty-text="t.storeProductNoBundles"
          :add-label="t.storePickAppsButton"
          :add-disabled="!pickerCandidates.length"
          :busy="busy"
          @add="bundlePickerOpen = true"
          @remove="removeBundles"
        />
      </section>

      <div class="modal-actions store-admin-dialog-actions">
        <button type="button" :disabled="busy" @click="$emit('close')">
          {{ t.cancel }}
        </button>
        <button type="button" class="primary" :disabled="!canSave" @click="submit">
          <Icon :name="isEdit ? 'check' : 'plus'" :size="18" />
          {{ isEdit ? t.storeSave : t.storeCreateProductButton }}
        </button>
      </div>
    </div>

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

    <StoreAppPickerDialog
      v-if="bundlePickerOpen"
      :bundles="pickerCandidates"
      :busy="busy"
      @close="bundlePickerOpen = false"
      @confirm="onPickedBundles"
    />

    <ConfirmDialog
      v-if="deleteConfirmOpen && product"
      :title="t.storeDeleteProductsConfirmTitle(1)"
      :action="t.storeDeleteProduct"
      tone="danger"
      icon="trash"
      :busy="busy"
      @close="deleteConfirmOpen = false"
      @confirm="confirmDelete"
    >
      <p>{{ t.storeDeleteProductsConfirmText }}</p>
      <p>
        <strong>{{ product.name }}</strong>
      </p>
    </ConfirmDialog>
  </Modal>
</template>

<style scoped>
.product-head-card {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--s3);
  padding: var(--s3);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
  background: var(--soft);
}
.product-head-meta {
  display: flex;
  flex-direction: column;
  gap: var(--s1);
  min-width: 0;
  flex: 1 1 200px;
}
.icon-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
}
.product-head-sub {
  font-size: var(--sm);
}
.product-delete-btn {
  margin-left: auto;
}
.product-top-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
  gap: var(--s2) var(--s3);
}
.store-admin-field :deep(.select-trigger) {
  width: 100%;
}
@media (max-width: 600px) {
  .product-top-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
