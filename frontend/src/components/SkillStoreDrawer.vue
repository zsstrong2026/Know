<template>
  <SettingDrawer v-model:visible="drawerVisible" :title="t('settings.skills.store.title')"
    :description="t('settings.skills.store.description')" icon="shop" width="760px" :min-width="600"
    :max-width="1040" storage-key="setting-drawer:width:skill-store" :hide-footer="true" :z-index="2550">
    <div class="skill-store">
      <div class="skill-store__toolbar">
        <t-input v-model="keyword" class="skill-store__search"
          :placeholder="t('settings.skills.store.searchPlaceholder')"
          :aria-label="t('settings.skills.store.searchPlaceholder')" clearable @enter="searchNow">
          <template #prefix-icon><t-icon name="search" size="16px" /></template>
        </t-input>
        <t-select v-model="category" class="skill-store__filter" :options="categoryOptions"
          :aria-label="t('settings.skills.store.categoryLabel')" @change="searchNow" />
        <t-select v-model="sortBy" class="skill-store__filter" :options="sortOptions"
          :aria-label="t('settings.skills.store.sortLabel')" @change="searchNow" />
      </div>

      <div v-if="loading" class="skill-store__state">
        <t-loading :text="t('common.loading')" />
      </div>
      <div v-else-if="error" class="skill-store__state">
        <t-empty :description="error" />
        <t-button variant="outline" @click="load">{{ t('common.retry') }}</t-button>
      </div>
      <div v-else-if="items.length === 0" class="skill-store__state">
        <t-empty :description="t('settings.skills.store.empty')" />
      </div>
      <div v-else class="skill-store__list">
        <article v-for="item in items" :key="itemKey(item)" class="store-card">
          <img v-if="item.icon_url" :src="item.icon_url" class="store-card__icon" alt="" loading="lazy" />
          <span v-else class="store-card__icon store-card__icon--fallback" aria-hidden="true">
            {{ initial(item.name) }}
          </span>
          <div class="store-card__body">
            <div class="store-card__head">
              <h4 class="store-card__name" :title="item.name">{{ item.name }}</h4>
              <span v-if="item.version" class="store-card__version">{{ item.version }}</span>
            </div>
            <p class="store-card__meta">
              <span v-if="item.owner">{{ item.owner }}</span>
              <span v-if="item.stars">{{ t('settings.skills.store.stars', { count: formatCount(item.stars) }) }}</span>
              <span v-if="item.downloads">
                {{ t('settings.skills.store.downloads', { count: formatCount(item.downloads) }) }}
              </span>
            </p>
            <p class="store-card__desc">{{ item.description || t('settings.skills.store.noDescription') }}</p>
          </div>
          <t-button class="store-card__action" size="small" theme="primary" variant="outline"
            :loading="downloadingKey === itemKey(item)"
            :disabled="!!downloadingKey && downloadingKey !== itemKey(item)" @click="download(item)">
            <template #icon><t-icon name="download" size="14px" /></template>
            {{ t('settings.skills.store.download') }}
          </t-button>
        </article>
      </div>

      <div v-if="!loading && !error && total > 0" class="skill-store__footer">
        <span class="skill-store__total">{{ t('settings.skills.store.total', { total }) }}</span>
        <t-pagination v-if="total > PAGE_SIZE" :current="page" :total="total" :page-size="PAGE_SIZE"
          @change="onPageChange" />
      </div>
    </div>
  </SettingDrawer>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import {
  listSkillStore,
  listSkillStoreCategories,
  registerSkillCatalogFromStore,
  type SkillCatalogRegisterResult,
  type SkillStoreCategory,
  type SkillStoreItem,
} from '@/api/skill'

const PAGE_SIZE = 10

const props = defineProps<{
  visible: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'registered', payload: { result: SkillCatalogRegisterResult; item: SkillStoreItem }): void
}>()

const { t, locale } = useI18n()

const keyword = ref('')
const category = ref('all')
const sortBy = ref('stars')
const page = ref(1)
const items = ref<SkillStoreItem[]>([])
const total = ref(0)
const loading = ref(false)
const error = ref('')
const categories = ref<SkillStoreCategory[]>([])
const downloadingKey = ref('')

let searchTimer: ReturnType<typeof setTimeout> | null = null
let requestSeq = 0

const drawerVisible = computed({
  get: () => props.visible,
  set: (value: boolean) => emit('update:visible', value),
})

const categoryOptions = computed(() => [
  { label: t('settings.skills.store.categoryAll'), value: 'all' },
  ...categories.value.map((entry) => ({ label: entry.name, value: entry.key })),
])

const sortOptions = computed(() => [
  { label: t('settings.skills.store.sortStars'), value: 'stars' },
  { label: t('settings.skills.store.sortDownloads'), value: 'downloads' },
  { label: t('settings.skills.store.sortUpdated'), value: 'updated_at' },
  { label: t('settings.skills.store.sortTrending'), value: 'trending' },
])

function itemKey(item: SkillStoreItem): string {
  return `${item.namespace}/${item.slug}`
}

function initial(name: string): string {
  return (name.trim()[0] || 'S').toUpperCase()
}

function formatCount(value: number): string {
  try {
    return new Intl.NumberFormat(locale.value, { notation: 'compact', maximumFractionDigits: 1 }).format(value)
  } catch {
    return String(value)
  }
}

async function loadCategories() {
  try {
    const res = await listSkillStoreCategories()
    categories.value = res?.data || []
  } catch {
    // 分类加载失败不影响技能列表浏览，保留“全部分类”即可。
    categories.value = []
  }
}

async function load() {
  const seq = ++requestSeq
  loading.value = true
  error.value = ''
  try {
    const res = await listSkillStore({
      keyword: keyword.value,
      category: category.value === 'all' ? '' : category.value,
      sortBy: sortBy.value,
      order: 'desc',
      page: page.value,
      pageSize: PAGE_SIZE,
    })
    if (seq !== requestSeq) return
    items.value = res?.data?.items || []
    total.value = res?.data?.total || 0
  } catch {
    if (seq !== requestSeq) return
    items.value = []
    total.value = 0
    error.value = t('settings.skills.store.loadFailed')
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function searchNow() {
  if (searchTimer) {
    clearTimeout(searchTimer)
    searchTimer = null
  }
  page.value = 1
  void load()
}

function onPageChange(pageInfo: { current: number }) {
  if (pageInfo.current === page.value) return
  page.value = pageInfo.current
  void load()
}

watch(keyword, () => {
  if (!props.visible) return
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => searchNow(), 300)
})

watch(() => props.visible, (visible) => {
  if (!visible) return
  keyword.value = ''
  category.value = 'all'
  sortBy.value = 'stars'
  page.value = 1
  error.value = ''
  if (categories.value.length === 0) void loadCategories()
  void load()
})

onUnmounted(() => {
  if (searchTimer) clearTimeout(searchTimer)
})

function confirmOverwrite(item: SkillStoreItem) {
  const dialog = DialogPlugin.confirm({
    header: t('settings.skills.store.overwriteTitle'),
    body: t('settings.skills.store.overwriteConfirm', { name: item.name }),
    theme: 'warning',
    confirmBtn: { content: t('settings.skills.store.confirmOverwrite'), theme: 'primary' },
    cancelBtn: t('common.cancel'),
    onConfirm: () => {
      dialog.destroy()
      void doDownload(item, true)
    },
    onClose: () => dialog.destroy(),
  })
}

async function doDownload(item: SkillStoreItem, overwrite = false) {
  const key = itemKey(item)
  downloadingKey.value = key
  try {
    const res = await registerSkillCatalogFromStore(item.slug, item.namespace, overwrite)
    const result = res?.data
    if (!result?.id) throw new Error(t('settings.skills.store.downloadFailed'))
    emit('registered', { result, item })
  } catch (e: any) {
    // 目录按名称 upsert，后端返回 409 表示已有同名技能，确认后再覆盖下载。
    if (!overwrite && (e?.$httpStatus === 409 || e?.status === 409)) {
      confirmOverwrite(item)
      return
    }
    MessagePlugin.error(e?.message || t('settings.skills.store.downloadFailed'))
  } finally {
    if (downloadingKey.value === key) downloadingKey.value = ''
  }
}

function download(item: SkillStoreItem) {
  if (downloadingKey.value) return
  void doDownload(item)
}
</script>

<style scoped lang="less">
.skill-store {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 0;
}

.skill-store__toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.skill-store__search {
  flex: 1 1 240px;
  min-width: 200px;
}

.skill-store__filter {
  width: 140px;
  flex-shrink: 0;
}

.skill-store__state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  min-height: 240px;
  color: var(--td-text-color-secondary);
}

.skill-store__list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.store-card {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md, 8px);
  background: var(--td-bg-color-container);
  transition: border-color var(--app-motion-fast) ease, background var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--td-brand-color-light);
    background: var(--td-bg-color-container-hover);
  }
}

.store-card__icon {
  flex-shrink: 0;
  width: 40px;
  height: 40px;
  border-radius: var(--app-radius-sm, 6px);
  object-fit: cover;
  background: var(--td-bg-color-secondarycontainer);
}

.store-card__icon--fallback {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--td-brand-color);
  font-size: var(--app-text-lg, 16px);
  font-weight: 600;
}

.store-card__body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.store-card__head {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.store-card__name {
  margin: 0;
  font-size: var(--app-text-base, 14px);
  font-weight: 600;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.store-card__version {
  flex-shrink: 0;
  padding: 0 6px;
  border-radius: var(--app-radius-pill, 999px);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs, 12px);
  line-height: 18px;
}

.store-card__meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs, 12px);
  line-height: 18px;
}

.store-card__desc {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm, 13px);
  line-height: 1.5;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-word;
}

.store-card__action {
  flex-shrink: 0;
  align-self: center;
}

.skill-store__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.skill-store__total {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm, 13px);
}
</style>
