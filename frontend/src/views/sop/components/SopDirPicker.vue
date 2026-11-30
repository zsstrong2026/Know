<template>
  <t-dialog
    :visible="visible"
    width="620px"
    placement="center"
    :header="$t('sop.dirPicker.title')"
    :confirm-btn="{ content: $t('sop.dirPicker.use'), disabled: !current }"
    :cancel-btn="$t('common.cancel')"
    :on-confirm="confirm"
    :on-close="close"
    @close="close"
  >
    <div class="sop-dirpicker">
      <div class="sop-dirpicker-bar">
        <t-button size="small" variant="text" :disabled="!parent" @click="load(parent)">
          ↑ {{ $t('sop.dirPicker.up') }}
        </t-button>
        <t-input
          v-model="draftPath"
          class="sop-mono"
          :placeholder="$t('sop.dirPicker.pathPlaceholder')"
          @enter="load(draftPath)"
        />
        <t-button size="small" variant="outline" @click="load(draftPath)">
          {{ $t('sop.dirPicker.go') }}
        </t-button>
      </div>

      <div class="sop-dirpicker-list">
        <t-loading v-if="loading" size="small" class="sop-dirpicker-loading" />
        <template v-else>
          <button
            v-for="dir in dirs"
            :key="dir.path"
            type="button"
            class="sop-dirpicker-item"
            @click="load(dir.path)"
          >
            <t-icon name="folder" />
            <span>{{ dir.name }}</span>
          </button>
          <t-empty v-if="!dirs.length" :description="$t('sop.dirPicker.empty')" />
        </template>
      </div>

      <div v-if="truncated" class="sop-hint">{{ $t('sop.dirPicker.truncated') }}</div>
      <div class="sop-hint">
        {{ $t('sop.dirPicker.current') }} <span class="sop-mono">{{ current }}</span>
      </div>
      <div v-if="error" class="sop-form-error">{{ error }}</div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { listHostDirs, type HostDirEntry } from '@/api/system';

const props = defineProps<{ visible: boolean; initial?: string }>();
const emit = defineEmits<{ 'update:visible': [boolean]; picked: [string] }>();

const { t } = useI18n();
const dirs = ref<HostDirEntry[]>([]);
const current = ref('');
const parent = ref('');
const draftPath = ref('');
const truncated = ref(false);
const loading = ref(false);
const error = ref('');

/** 加载某个目录；失败保留上一个目录，避免弹窗变空白。 */
async function load(path: string) {
  if (loading.value) return;
  loading.value = true;
  error.value = '';
  try {
    const res = await listHostDirs(path || undefined);
    const data = res.data;
    dirs.value = data?.dirs || [];
    current.value = data?.path || '';
    parent.value = data?.parent || '';
    draftPath.value = current.value;
    truncated.value = !!data?.truncated;
  } catch (e: any) {
    error.value = e?.message || t('sop.dirPicker.loadFailed');
  } finally {
    loading.value = false;
  }
}

function close() {
  emit('update:visible', false);
}

function confirm() {
  if (!current.value) return;
  emit('picked', current.value);
  close();
}

// 打开时从已选路径（或后端默认起点）开始；相对路径交给后端给默认起点
watch(
  () => props.visible,
  (open) => {
    if (!open) return;
    dirs.value = [];
    error.value = '';
    const start = (props.initial || '').trim();
    const absolute = /^([/\\]|[A-Za-z]:[\\/])/.test(start);
    void load(absolute ? start : '');
  },
);
</script>

<style lang="less" scoped>
.sop-dirpicker {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.sop-dirpicker-bar {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.sop-dirpicker-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  height: 300px;
  overflow: auto;
  padding: var(--app-space-2);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
}

.sop-dirpicker-loading {
  margin: var(--app-space-5) auto;
}

.sop-dirpicker-item {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 6px 8px;
  border: none;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
  text-align: left;
  cursor: pointer;

  &:hover {
    background: var(--td-bg-color-secondarycontainer);
  }
}

.sop-mono {
  font-family: var(--app-font-family-mono);
}

.sop-hint {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
  overflow-wrap: anywhere;
}

.sop-form-error {
  color: var(--td-error-color);
  font-size: var(--app-text-sm);
}
</style>
