import type { Schema } from "~/utils/toolTestSchema";
import {
  formatTestArguments,
  parseTestArguments,
  testDefaults,
  testFields,
} from "~/utils/toolTestSchema";
import { createTestDrafts, readTestDrafts } from "~/utils/toolTestArguments";

export function useToolTestArguments(schema: () => Schema) {
  const mode = ref("form"),
    raw = ref("{}"),
    inputError = ref("");
  const fields = computed(() => testFields(schema()));
  const drafts = reactive<Record<string, string>>(Object.create(null));
  const present = reactive<Record<string, boolean>>(Object.create(null));
  const edited = reactive<Record<string, boolean>>(Object.create(null));

  function load(value: Record<string, unknown>) {
    raw.value = formatTestArguments(value, schema());
    const state = createTestDrafts(value, fields.value || []);
    for (const record of [drafts, present, edited])
      for (const key of Object.keys(record)) delete record[key];
    Object.assign(drafts, state.drafts);
    Object.assign(present, state.present);
    if (state.needsJson) mode.value = "json";
    inputError.value = "";
  }
  function argumentsValue() {
    try {
      const value =
        mode.value === "json" || !fields.value
          ? parseTestArguments(raw.value)
          : readTestDrafts(raw.value, fields.value, drafts, present, edited);
      inputError.value = "";
      return value;
    } catch (error) {
      inputError.value = (error as Error).message;
      throw error;
    }
  }
  function changeMode(value: string | number) {
    try {
      const args = argumentsValue();
      mode.value = String(value);
      load(args);
    } catch {
      /* Keep the invalid editor visible with its local error. */
    }
  }
  function reset() {
    mode.value = fields.value ? "form" : "json";
    load(testDefaults(schema()));
  }
  watch(schema, reset, { immediate: true });
  return {
    mode,
    raw,
    fields,
    drafts,
    edited,
    inputError,
    argumentsValue,
    changeMode,
    reset,
  };
}
