<script setup>
import { computed, onMounted, ref } from "vue";
import { useApp } from "@/state.js";
import { t } from "@/i18n.js";

const props = defineProps({
  modelValue: { type: Array, default: () => [] },
  label: { type: String, default: "" },
});
const emit = defineEmits(["update:modelValue"]);

const s = useApp();
// Favorite folders are only numbered by E-Hentai; the account usually renames
// them, so show the account's own names to make the right folder obvious.
const names = ref({});

onMounted(async () => {
  try {
    const { data } = await s.api("/api/favorites/categories");
    const map = {};
    for (const category of data.categories || []) {
      const name = String(category?.name || "").trim();
      if (name) map[Number(category.id)] = name;
    }
    names.value = map;
  } catch {
    names.value = {};
  }
});

const selectedIDs = computed(
  () => new Set((props.modelValue || []).map(Number).filter(Number.isInteger)),
);

function labelFor(id) {
  const name = names.value[id];
  return name
    ? t("subscription.favcat_option", { id, name })
    : t("subscription.preset_favcat_item", { id });
}

function update(ids) {
  emit("update:modelValue", [...ids].sort((a, b) => a - b));
}

function toggleFavcat(id) {
  const next = new Set(selectedIDs.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  update(next);
}
</script>

<template>
  <fieldset class="space-y-2">
    <legend v-if="label" class="sr-only">{{ label }}</legend>
    <div class="flex items-center justify-between gap-2">
      <span v-if="label" class="text-xs font-semibold">{{ label }}</span>
      <button
        v-if="selectedIDs.size"
        type="button"
        class="shrink-0 cursor-pointer text-[11px] text-primary hover:underline"
        @click="update(new Set())"
      >
        {{ t("home_editor.facet_clear_all") }}
      </button>
    </div>
    <div class="flex flex-wrap gap-1.5">
      <button
        v-for="id in 10"
        :key="id - 1"
        type="button"
        role="checkbox"
        :aria-checked="selectedIDs.has(id - 1)"
        class="h-8 cursor-pointer rounded-full border px-3 text-xs transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        :class="
          selectedIDs.has(id - 1)
            ? 'border-border bg-muted/40 font-medium text-muted-foreground line-through decoration-muted-foreground/60'
            : 'border-border/80 bg-muted/30 font-medium text-foreground hover:border-foreground/40'
        "
        @click="toggleFavcat(id - 1)"
      >
        {{ labelFor(id - 1) }}
      </button>
    </div>
  </fieldset>
</template>
