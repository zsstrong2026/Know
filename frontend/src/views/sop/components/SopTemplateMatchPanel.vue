<template>
  <!-- 推荐模板区块：loading / 失败 / 三态（匹配、缺模板、超出能力边界） -->
  <div v-if="loading" class="sop-match sop-match--loading">
    <div class="sop-match__head">
      <span class="sop-match__title">{{ $t('sop.create.tplMatch.blockTitle') }}</span>
      <span class="sop-match__pill">{{ $t('sop.create.tplMatch.loadingShort') }}</span>
      <span class="sop-match__sub">MATCHING</span>
    </div>
    <p class="sop-match__desc">{{ $t('sop.create.tplMatch.loading') }}</p>
  </div>

  <div v-else-if="error && !match" class="sop-match sop-match--warn">
    <div class="sop-match__head">
      <span class="sop-match__title">{{ $t('sop.create.tplMatch.blockTitle') }}</span>
      <span class="sop-match__sub">ERROR</span>
    </div>
    <p class="sop-match__desc">{{ error || $t('sop.create.tplMatch.failed') }}</p>
    <div class="sop-match__acts">
      <button type="button" class="sop-match__btn sop-match__btn--sm" @click="emit('retry')">
        {{ $t('sop.create.tplMatch.retry') }}
      </button>
    </div>
  </div>

  <div v-else-if="match" class="sop-match" :class="`sop-match--${tone}`">
    <div class="sop-match__head">
      <span class="sop-match__title">{{ $t('sop.create.tplMatch.blockTitle') }}</span>
      <span class="sop-match__pill">{{ pillLabel }}</span>
      <span class="sop-match__sub">{{ headMeta }}</span>
    </div>

    <p v-if="match.basis === 'draft'" class="sop-match__note sop-match__note--info">
      {{ $t('sop.create.tplMatch.draftHint') }}
    </p>
    <p v-if="keptNote" class="sop-match__note">{{ keptNote }}</p>

    <!-- 匹配：主选 + 备选 -->
    <template v-if="match.status === 'matched' && match.primary">
      <div class="sop-match__row sop-match__row--primary">
        <div class="sop-match__row-main">
          <div class="sop-match__name">
            {{ match.primary.name }}
            <span class="sop-match__chip sop-match__chip--rec">{{ $t('sop.create.tplMatch.primaryTag') }}</span>
            <span v-for="m in match.primary.missing_inputs" :key="m.key" class="sop-match__chip sop-match__chip--miss">
              {{ $t('sop.create.tplMatch.missingItem', { item: m.label }) }}
            </span>
          </div>
          <p class="sop-match__reason">{{ match.primary.reason }}</p>
        </div>
        <div class="sop-match__row-act">
          <span v-if="currentBinding === match.primary.template_id" class="sop-match__adopted">
            {{ $t('sop.create.tplMatch.adopted') }}
          </span>
          <button
            v-else
            type="button"
            class="sop-match__btn sop-match__btn--sm"
            @click="emit('adopt', match.primary.template_id)"
          >
            {{ $t('sop.create.tplMatch.adopt') }}
          </button>
        </div>
      </div>

      <div v-for="alt in match.alternatives" :key="alt.template_id" class="sop-match__row">
        <div class="sop-match__row-main">
          <div class="sop-match__name">
            {{ alt.name }}
            <span class="sop-match__chip">{{ $t('sop.create.tplMatch.altTag') }}</span>
            <span v-for="m in alt.missing_inputs" :key="m.key" class="sop-match__chip sop-match__chip--miss">
              {{ $t('sop.create.tplMatch.missingItem', { item: m.label }) }}
            </span>
          </div>
          <p class="sop-match__reason">{{ alt.reason }}</p>
        </div>
        <div class="sop-match__row-act">
          <span v-if="currentBinding === alt.template_id" class="sop-match__adopted">
            {{ $t('sop.create.tplMatch.adopted') }}
          </span>
          <button
            v-else
            type="button"
            class="sop-match__btn sop-match__btn--sm"
            @click="emit('adopt', alt.template_id)"
          >
            {{ $t('sop.create.tplMatch.adopt') }}
          </button>
        </div>
      </div>
    </template>

    <!-- 缺模板 -->
    <template v-else-if="match.status === 'no_template'">
      <p class="sop-match__sum">
        {{ match.library_empty ? $t('sop.create.tplMatch.libraryEmptyTitle') : $t('sop.create.tplMatch.statusNoTemplate') }}
      </p>
      <p class="sop-match__desc">{{ match.reason }}</p>
      <div v-if="match.closest" class="sop-match__diff">
        <div class="sop-match__diff-head">
          <span class="sop-match__diff-name">
            {{ $t('sop.create.tplMatch.closest', { name: match.closest.name }) }}
          </span>
          <span v-if="currentBinding === match.closest.template_id" class="sop-match__adopted">
            {{ $t('sop.create.tplMatch.adopted') }}
          </span>
          <button
            v-else
            type="button"
            class="sop-match__btn sop-match__btn--sm"
            @click="emit('adopt', match.closest.template_id)"
          >
            {{ $t('sop.create.tplMatch.useClosest') }}
          </button>
        </div>
        <ul class="sop-match__diffs">
          <li v-for="(d, i) in match.closest.diffs" :key="i">{{ d }}</li>
        </ul>
      </div>
      <div class="sop-match__acts">
        <button type="button" class="sop-match__btn sop-match__btn--primary" @click="emit('create-template')">
          {{ match.library_empty ? $t('sop.create.tplMatch.createTemplate') : $t('sop.create.tplMatch.createTemplate') }}
        </button>
      </div>
    </template>

    <!-- 超出能力边界 -->
    <template v-else-if="match.status === 'out_of_boundary'">
      <p class="sop-match__desc">{{ match.reason }}</p>
      <ul class="sop-match__reasons">
        <li v-for="(r, i) in match.out_of_boundary?.reasons || []" :key="i" class="sop-match__reason-item">
          <b>{{ r.label }}</b>
          <p>{{ r.detail }}</p>
        </li>
      </ul>
      <div v-if="match.closest" class="sop-match__diff">
        <div class="sop-match__diff-head">
          <span class="sop-match__diff-name">
            {{ $t('sop.create.tplMatch.closest', { name: match.closest.name }) }}
          </span>
        </div>
        <ul class="sop-match__diffs">
          <li v-for="(d, i) in match.closest.diffs" :key="i">{{ d }}</li>
        </ul>
      </div>
      <p class="sop-match__sug-title">{{ $t('sop.create.tplMatch.suggestionsTitle') }}</p>
      <div class="sop-match__sugs">
        <button
          v-for="code in match.out_of_boundary?.suggestions || []"
          :key="code"
          type="button"
          class="sop-match__sug"
          @click="emit('suggestion', code)"
        >
          {{ suggestionLabel(code) }}
        </button>
      </div>
      <div class="sop-match__acts">
        <button type="button" class="sop-match__weak" @click="emit('create-template')">
          {{ $t('sop.create.tplMatch.createAnywayWeak') }}
        </button>
      </div>
    </template>

    <p v-if="match.basis === 'breakdown' && match.status === 'matched' && error" class="sop-match__desc">
      {{ error }}
    </p>
  </div>
</template>

<script setup lang="ts">
/**
 * 推荐模板区块（三态 + loading/error）。
 *
 * 只负责展示与抛出用户动作；预选/不覆盖、下拉绑定与创建模板由父级弹窗裁决，
 * 避免同一套规则散落在展示组件里。
 */
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { SopTemplateMatch } from '@/api/sop';

const props = defineProps<{
  match: SopTemplateMatch | null;
  error?: string;
  loading?: boolean;
  /** 当前下拉绑定值：'__default__' / '__none__' / 模板 id */
  currentBinding: string;
  touched: boolean;
}>();

const emit = defineEmits<{
  adopt: [templateId: string];
  retry: [];
  'create-template': [];
  suggestion: [code: string];
}>();

const { t } = useI18n();

const tone = computed(() => {
  if (!props.match) return 'warn';
  if (props.match.status === 'matched') return 'ok';
  if (props.match.status === 'out_of_boundary') return 'alert';
  return 'warn';
});

const pillLabel = computed(() => {
  const m = props.match;
  if (!m) return '';
  if (m.status === 'matched') return t('sop.create.tplMatch.statusMatched');
  if (m.status === 'no_template') {
    return m.library_empty ? t('sop.create.tplMatch.libraryEmptyPill') : t('sop.create.tplMatch.statusNoTemplate');
  }
  return t('sop.create.tplMatch.statusOutOfBoundary');
});

const headMeta = computed(() => {
  const m = props.match;
  if (!m) return '';
  if (m.status !== 'matched') return m.status === 'out_of_boundary' ? 'OUT OF BOUNDARY' : 'NO MATCH';
  const altCount = m.alternatives?.length || 0;
  return altCount ? t('sop.create.tplMatch.metaMatchedWithAlt', { n: altCount }) : t('sop.create.tplMatch.metaMatched');
});

/** 用户手动选过且与主选不同时的保留提示（手动选 none/default 各用专门文案）。 */
const keptNote = computed(() => {
  const m = props.match;
  if (!m || m.status !== 'matched' || !m.primary || !props.touched) return '';
  if (m.primary.template_id === props.currentBinding) return '';
  if (props.currentBinding === '__none__') return t('sop.create.tplMatch.hintKeptNone');
  if (props.currentBinding === '__default__') return t('sop.create.tplMatch.hintKeptDefault');
  return t('sop.create.tplMatch.keptManual');
});

function suggestionLabel(code: string): string {
  const key = `sop.create.tplMatch.suggestions.${code}`;
  const label = t(key);
  return label === key ? code : label;
}
</script>

<style lang="less" scoped>
.sop-match {
  margin-top: var(--app-space-3);
  padding: 11px 12px 12px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);

  &--ok {
    border-color: color-mix(in srgb, var(--sop-moss) 25%, var(--sop-line));
    background: color-mix(in srgb, var(--sop-moss) 4%, var(--sop-card));
  }

  &--warn {
    border-color: color-mix(in srgb, var(--sop-amber, #a56a1c) 30%, var(--sop-line));
    background: color-mix(in srgb, var(--sop-amber, #a56a1c) 5%, var(--sop-card));
  }

  &--alert {
    border-color: color-mix(in srgb, var(--sop-red, #b0452f) 30%, var(--sop-line));
    background: color-mix(in srgb, var(--sop-red, #b0452f) 5%, var(--sop-card));
  }
}

.sop-match__head {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  margin-bottom: 8px;
}

.sop-match__title {
  color: var(--sop-ink);
  font-size: var(--app-text-xs);
  font-weight: 600;
}

.sop-match__pill {
  display: inline-flex;
  align-items: center;
  height: 17px;
  padding: 0 6px;
  border-radius: 999px;
  font-size: 9px;
  font-weight: 600;
  white-space: nowrap;
}

.sop-match--ok .sop-match__pill {
  background: var(--sop-moss);
  color: var(--sop-card);
}

.sop-match--warn .sop-match__pill {
  border: 1px solid color-mix(in srgb, var(--sop-amber, #a56a1c) 35%, transparent);
  background: color-mix(in srgb, var(--sop-amber, #a56a1c) 12%, var(--sop-card));
  color: var(--sop-amber, #a56a1c);
}

.sop-match--alert .sop-match__pill {
  border: 1px solid color-mix(in srgb, var(--sop-red, #b0452f) 35%, transparent);
  background: color-mix(in srgb, var(--sop-red, #b0452f) 10%, var(--sop-card));
  color: var(--sop-red, #b0452f);
}

.sop-match--loading .sop-match__pill {
  border: 1px solid var(--sop-line);
  background: var(--sop-surface-soft);
  color: var(--sop-muted);
}

.sop-match__sub {
  margin-left: auto;
  color: var(--sop-muted);
  font-family: var(--app-font-mono, monospace);
  font-size: 8.5px;
  letter-spacing: 0.04em;
}

.sop-match__note {
  margin: 0 0 8px;
  padding: 5px 8px;
  border-radius: var(--app-radius-sm);
  background: color-mix(in srgb, var(--sop-amber, #a56a1c) 10%, transparent);
  color: var(--sop-amber, #a56a1c);
  font-size: 10px;
  line-height: 1.55;

  &--info {
    background: color-mix(in srgb, var(--sop-moss) 8%, transparent);
    color: var(--sop-moss);
  }
}

.sop-match__sum {
  margin: 0 0 4px;
  color: var(--sop-ink);
  font-size: var(--app-text-xs);
  font-weight: 600;
  line-height: 1.55;
}

.sop-match__desc {
  margin: 0 0 8px;
  color: var(--sop-ink-2, var(--sop-ink));
  font-size: 10.5px;
  line-height: 1.65;

  &:last-child {
    margin-bottom: 0;
  }
}

.sop-match__row {
  display: flex;
  gap: 9px;
  margin-top: 6px;
  padding: 8px 9px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);

  &--primary {
    border-color: color-mix(in srgb, var(--sop-moss) 30%, var(--sop-line));
  }
}

.sop-match__row-main {
  flex: 1;
  min-width: 0;
}

.sop-match__row-act {
  flex: none;
  align-self: center;
}

.sop-match__name {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  color: var(--sop-ink);
  font-size: var(--app-text-xs);
  font-weight: 600;
}

.sop-match__reason {
  margin: 3px 0 0;
  color: var(--sop-muted);
  font-size: 10.5px;
  line-height: 1.6;
}

.sop-match__chip {
  display: inline-flex;
  align-items: center;
  height: 16px;
  padding: 0 5px;
  border-radius: var(--app-radius-xs);
  background: var(--sop-surface-soft);
  color: var(--sop-ink-2, var(--sop-ink));
  font-size: 9px;
  font-weight: 500;

  &--rec {
    background: color-mix(in srgb, var(--sop-moss) 12%, transparent);
    color: var(--sop-moss);
  }

  &--miss {
    background: color-mix(in srgb, var(--sop-amber, #a56a1c) 12%, transparent);
    color: var(--sop-amber, #a56a1c);
  }
}

.sop-match__adopted {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 8px;
  border-radius: var(--app-radius-sm);
  background: color-mix(in srgb, var(--sop-moss) 12%, transparent);
  color: var(--sop-moss);
  font-size: 10px;
}

.sop-match__btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 28px;
  padding: 0 11px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-card);
  color: var(--sop-ink-2, var(--sop-ink));
  font-size: 11px;
  cursor: pointer;
  transition: all 0.16s;

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }

  &--primary {
    border-color: var(--sop-moss);
    background: var(--sop-moss);
    color: var(--sop-card);

    &:hover {
      border-color: var(--sop-moss);
      color: var(--sop-card);
      filter: brightness(0.95);
    }
  }
}

.sop-match__diff {
  margin-top: 7px;
  padding: 8px 9px;
  border: 1px dashed var(--sop-line-2);
  border-radius: var(--app-radius-sm);
  background: var(--sop-surface-soft);
}

.sop-match__diff-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;

  .sop-match__btn,
  .sop-match__adopted {
    margin-left: auto;
  }
}

.sop-match__diff-name {
  color: var(--sop-ink-2, var(--sop-ink));
  font-size: 10.5px;
  font-weight: 600;
}

.sop-match__diffs {
  margin: 5px 0 0;
  padding-left: 14px;
  color: var(--sop-muted);
  font-size: 10px;
  line-height: 1.65;
}

.sop-match__acts {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 9px;
}

.sop-match__reasons {
  margin: 6px 0 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.sop-match__reason-item {
  padding: 7px 9px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: color-mix(in srgb, var(--sop-card) 75%, transparent);

  b {
    display: block;
    color: var(--sop-red, #b0452f);
    font-size: 10.5px;
    font-weight: 600;
  }

  p {
    margin: 2px 0 0;
    color: var(--sop-ink-2, var(--sop-ink));
    font-size: 10px;
    line-height: 1.6;
  }
}

.sop-match__sug-title {
  margin: 9px 0 0;
  color: var(--sop-muted);
  font-size: 10px;
}

.sop-match__sugs {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin-top: 5px;
}

.sop-match__sug {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 8px;
  border: 1px solid var(--sop-line);
  border-radius: 999px;
  background: var(--sop-card);
  color: var(--sop-ink-2, var(--sop-ink));
  font-size: 10px;
  cursor: pointer;

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }
}

.sop-match__weak {
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--sop-muted);
  font-size: 10px;
  text-decoration: underline;
  text-underline-offset: 2px;
  cursor: pointer;

  &:hover {
    color: var(--sop-amber, #a56a1c);
  }
}
</style>
