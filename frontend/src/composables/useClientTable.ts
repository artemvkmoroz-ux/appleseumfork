import { computed, ref, watch, type ComputedRef, type Ref } from 'vue'
import type { PageDirection } from '../api/pagination.ts'
import { prepareSearchQuery, type SearchQuery } from '../api/searchNorm.ts'
import { type PageSizeResource } from './pageSizeStorage.ts'
import { usePageSizing } from './usePageSizing.ts'

export interface UseClientTableOptions<T> {
  items: () => readonly T[]
  getId: (item: T) => string
  pageSizeKey: PageSizeResource | (() => PageSizeResource)
  defaultSort?: string
  defaultDirection?: 'asc' | 'desc'
  filter?: (item: T, q: SearchQuery) => boolean
  sortBy?: (a: T, b: T, sort: string, dir: 1 | -1) => number
  disabled?: () => boolean
  pruneSelection?: boolean
}

export interface ClientTableState<T> {
  query: Ref<string>
  sort: Ref<string>
  direction: Ref<'asc' | 'desc'>
  pageIndex: Ref<number>
  selected: Ref<Set<string>>
  menu: Ref<boolean>
  limit: Ref<number>
  filtered: ComputedRef<readonly T[]>
  sorted: ComputedRef<readonly T[]>
  pageCount: ComputedRef<number>
  pageRows: ComputedRef<readonly T[]>
  allFilteredSelected: ComputedRef<boolean>
  someFilteredSelected: ComputedRef<boolean>
  changeSort: (key: string) => void
  toggle: (id: string) => void
  selectAll: () => void
  clearSelection: () => void
  toggleAll: () => void
  navigate: (dir: PageDirection) => void
  changePageSize: (size: number) => void
}

export function useClientTable<T>(opts: UseClientTableOptions<T>): ClientTableState<T> {
  const query = ref('')
  const sort = ref(opts.defaultSort ?? 'name')
  const direction = ref<'asc' | 'desc'>(opts.defaultDirection ?? 'asc')
  const pageIndex = ref(0)
  const selected = ref(new Set<string>())
  const menu = ref(false)
  const sizeKey =
    typeof opts.pageSizeKey === 'function'
      ? opts.pageSizeKey
      : () => opts.pageSizeKey as PageSizeResource
  const { limit, choosePageSize } = usePageSizing(sizeKey)

  const filtered = computed<readonly T[]>(() => {
    const list = opts.items()
    if (!opts.filter) return list
    const q = prepareSearchQuery(query.value)
    if (!q.norm) return q.hasInput ? [] : list
    return list.filter((item) => opts.filter!(item, q))
  })

  const sorted = computed<readonly T[]>(() => {
    if (!opts.sortBy) return filtered.value
    const dir: 1 | -1 = direction.value === 'asc' ? 1 : -1
    const key = sort.value
    return [...filtered.value].sort((a, b) => opts.sortBy!(a, b, key, dir))
  })

  const pageCount = computed(() => Math.max(1, Math.ceil(sorted.value.length / limit.value)))
  const pageRows = computed(() => {
    const start = pageIndex.value * limit.value
    return sorted.value.slice(start, start + limit.value)
  })

  const allFilteredSelected = computed(
    () =>
      filtered.value.length > 0 &&
      filtered.value.every((item) => selected.value.has(opts.getId(item))),
  )
  const someFilteredSelected = computed(
    () =>
      filtered.value.some((item) => selected.value.has(opts.getId(item))) &&
      !allFilteredSelected.value,
  )

  watch(pageCount, () => {
    if (pageIndex.value >= pageCount.value) pageIndex.value = pageCount.value - 1
  })

  watch([query, sort, direction, limit], () => {
    pageIndex.value = 0
  })

  if (opts.pruneSelection !== false) {
    watch(opts.items, (list) => {
      const valid = new Set(list.map(opts.getId))
      const next = new Set([...selected.value].filter((id) => valid.has(id)))
      if (next.size !== selected.value.size) selected.value = next
    })
  }

  function changeSort(key: string) {
    direction.value = sort.value === key && direction.value === 'asc' ? 'desc' : 'asc'
    sort.value = key
  }

  function toggle(id: string) {
    if (opts.disabled?.()) return
    const next = new Set(selected.value)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    selected.value = next
  }

  function selectAll() {
    if (opts.disabled?.()) return
    const next = new Set(selected.value)
    for (const item of filtered.value) next.add(opts.getId(item))
    selected.value = next
    menu.value = false
  }

  function clearSelection() {
    if (opts.disabled?.()) return
    selected.value = new Set()
    menu.value = false
  }

  function toggleAll() {
    if (opts.disabled?.()) return
    const next = new Set(selected.value)
    if (allFilteredSelected.value) {
      for (const item of filtered.value) next.delete(opts.getId(item))
    } else {
      for (const item of filtered.value) next.add(opts.getId(item))
    }
    selected.value = next
  }

  function navigate(dir: PageDirection) {
    if (dir === 'previous' && pageIndex.value > 0) pageIndex.value -= 1
    if (dir === 'next' && pageIndex.value + 1 < pageCount.value) pageIndex.value += 1
  }

  function changePageSize(size: number) {
    choosePageSize(size)
  }

  return {
    query,
    sort,
    direction,
    pageIndex,
    selected,
    menu,
    limit,
    filtered,
    sorted,
    pageCount,
    pageRows,
    allFilteredSelected,
    someFilteredSelected,
    changeSort,
    toggle,
    selectAll,
    clearSelection,
    toggleAll,
    navigate,
    changePageSize,
  }
}
