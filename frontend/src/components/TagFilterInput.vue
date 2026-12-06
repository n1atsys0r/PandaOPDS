<script setup>
import { computed, onUnmounted, ref, useId, watch } from "vue";
import { useApp } from "@/state.js";
import { t } from "@/i18n.js";
import { Input } from "@/components/ui/input";
import { moveSuggestionIndex, selectedSuggestion } from "@/tag-suggestions.js";
import { parseExcludedTag } from "@/subscription-view.js";

const props = defineProps({
  modelValue: { type: Array, default: () => [] },
  label: { type: String, default: "" },
});
const emit = defineEmits(["update:modelValue"]);

const s = useApp();
const listId = useId();
const draft = ref("");
const error = ref("");
const suggestions = ref([]);
const suggestionIndex = ref(-1);
const focused = ref(false);
let timer = null;
let controller = null;

const chips = computed(() => props.modelValue || []);

function stopRequest() {
  if (timer) clearTimeout(timer);
  timer = null;
  controller?.abort();
  controller = null;
}

function hideSuggestions() {
  stopRequest();
  suggestions.value = [];
  suggestionIndex.value = -1;
}

function setChips(next) {
  emit("update:modelValue", [...new Set(next)].sort());
}

function commit(value = draft.value) {
  const raw = String(value || "")
    .replace(/,+$/, "")
    .trim();
  if (!raw) {
    draft.value = "";
    return;
  }
  try {
    const tag = parseExcludedTag(raw);
    if (!chips.value.includes(tag)) setChips([...chips.value, tag]);
    draft.value = "";
    error.value = "";
  } catch (e) {
    error.value = e.message;
  }
}

function removeTag(tag) {
  setChips(chips.value.filter((item) => item !== tag));
}

function scheduleSuggestions() {
  stopRequest();
  suggestions.value = [];
  suggestionIndex.value = -1;
  if (!focused.value) return;
  const query = draft.value.trim();
  if (!query) return;
  timer = setTimeout(async () => {
    timer = null;
    const controller_ = new AbortController();
    controller = controller_;
    try {
      const { data } = await s.api(
        `/api/tags/suggestions?q=${encodeURIComponent(query)}`,
        { signal: controller_.signal },
      );
      if (controller_.signal.aborted || controller !== controller_) return;
      suggestions.value = data.suggestions || [];
      suggestionIndex.value = suggestions.value.length ? 0 : -1;
    } catch {
      if (!controller_.signal.aborted) hideSuggestions();
    }
  }, 180);
}

watch(draft, () => {
  error.value = "";
  scheduleSuggestions();
});

function selectSuggestion(suggestion) {
  commit(suggestion.query);
  hideSuggestions();
}

function handleKeydown(event) {
  if (event.key === "ArrowDown" && suggestions.value.length) {
    event.preventDefault();
    suggestionIndex.value = moveSuggestionIndex(
      suggestionIndex.value,
      suggestions.value.length,
      1,
    );
  } else if (event.key === "ArrowUp" && suggestions.value.length) {
    event.preventDefault();
    suggestionIndex.value = moveSuggestionIndex(
      suggestionIndex.value,
      suggestions.value.length,
      -1,
    );
  } else if (event.key === "Escape") {
    if (suggestions.value.length) {
      event.preventDefault();
      hideSuggestions();
    }
  } else if (event.key === "Enter" || event.key === ",") {
    event.preventDefault();
    const typed = draft.value.trim().replace(/,+$/, "");
    const suggestion = selectedSuggestion(
      suggestions.value,
      suggestionIndex.value,
    );
    // A fully typed tag wins over the highlighted suggestion; otherwise Enter
    // accepts the suggestion, matching the tag search box.
    commit(!typed && suggestion ? suggestion.query : draft.value);
    hideSuggestions();
  } else if (event.key === "Backspace" && !draft.value && chips.value.length) {
    removeTag(chips.value[chips.value.length - 1]);
  }
}

function handleFocus() {
  focused.value = true;
  scheduleSuggestions();
}

function handleBlur() {
  focused.value = false;
  commit();
  hideSuggestions();
}

onUnmounted(stopRequest);
</script>

<template>
  <fieldset class="space-y-2">
    <legend v-if="label" class="sr-only">{{ label }}</legend>
    <div class="flex items-center justify-between gap-2">
      <span v-if="label" class="text-xs font-semibold">{{ label }}</span>
      <span v-if="chips.length" class="text-[11px] text-muted-foreground">
        {{ chips.length }}
      </span>
    </div>
    <div
      v-if="chips.length"
      class="flex flex-wrap gap-1.5"
      :aria-label="label"
    >
      <span
        v-for="tag in chips"
        :key="tag"
        class="inline-flex h-7 items-center gap-1 rounded-full border border-border/80 bg-muted/40 pl-2.5 pr-1.5 text-xs"
      >
        {{ tag }}
        <button
          type="button"
          class="cursor-pointer rounded-full p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          :aria-label="`${t('common.remove')} ${tag}`"
          @click="removeTag(tag)"
        >
          <svg
            class="size-3"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
          >
            <path d="M18 6 6 18M6 6l12 12" />
          </svg>
        </button>
      </span>
    </div>
    <div class="relative">
      <Input
        v-model="draft"
        class="h-8 text-xs"
        role="combobox"
        aria-autocomplete="list"
        :aria-expanded="focused && suggestions.length > 0"
        :aria-controls="listId"
        @focus="handleFocus"
        @blur="handleBlur"
        @keydown="handleKeydown"
      />
      <ul
        v-if="focused && suggestions.length"
        :id="listId"
        role="listbox"
        class="absolute left-0 right-0 top-full z-50 mt-1 max-h-56 overflow-y-auto rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-md"
      >
        <li
          v-for="(suggestion, index) in suggestions"
          :key="suggestion.query"
          role="presentation"
        >
          <button
            type="button"
            role="option"
            :aria-selected="index === suggestionIndex"
            :class="[
              'flex w-full items-center rounded-sm px-2 py-1.5 text-left text-xs outline-none',
              index === suggestionIndex
                ? 'bg-accent text-accent-foreground'
                : 'hover:bg-accent/70',
            ]"
            @mousedown.prevent
            @mouseenter="suggestionIndex = index"
            @click="selectSuggestion(suggestion)"
          >
            {{ suggestion.display }}
          </button>
        </li>
      </ul>
    </div>
    <p v-if="error" class="text-xs text-destructive">{{ error }}</p>
  </fieldset>
</template>
