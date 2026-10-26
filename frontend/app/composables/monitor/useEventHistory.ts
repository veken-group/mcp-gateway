import type { MaybeRefOrGetter, Ref } from "vue";
import type { EventPage } from "~/types/monitor";
import { useMonitorClient } from "./useMonitorClient";
import { useMonitorRange } from "./useMonitorRange";

/** Load observations lazily and discard responses from an obsolete panel or range. */
export function useEventHistory(options: {
  base: MaybeRefOrGetter<string>;
  active: MaybeRefOrGetter<boolean>;
  revision: MaybeRefOrGetter<number>;
  kind: Ref<string>;
}) {
  const request = useMonitorClient();
  const { range, query } = useMonitorRange();
  const data = shallowRef<EventPage>();
  const windowRange = shallowRef<{ from: string; to: string }>();
  const loading = ref(false);
  const error = ref("");
  let dirty = true,
    scopeDirty = true,
    seq = 0;
  const visible = () => toValue(options.active);

  async function load() {
    if (!visible()) return;
    const current = ++seq;
    loading.value = true;
    error.value = "";
    try {
      const q = {
        ...query(),
        ...(!scopeDirty && windowRange.value ? windowRange.value : {}),
      };
      const result = await request<EventPage>(
        toValue(options.base) + "/events",
        {
          ...q,
          kind: options.kind.value,
          page: 1,
          pageSize: 20,
          excludeCalls: true,
          intervalsOnly: true,
        },
      );
      if (seq !== current) return;
      data.value = result;
      windowRange.value = { from: q.from, to: q.to };
      dirty = false;
      scopeDirty = false;
    } catch (e) {
      if (seq === current) error.value = (e as Error).message;
    } finally {
      if (seq === current) loading.value = false;
    }
  }
  function invalidate(newScope = false) {
    seq++;
    loading.value = false;
    dirty = true;
    scopeDirty ||= newScope;
    data.value = undefined;
    error.value = "";
    void load();
  }
  watch(
    () => [
      toValue(options.base),
      toValue(options.revision),
      range.value.preset,
      range.value.from,
      range.value.to,
    ],
    () => invalidate(true),
  );
  watch(options.kind, () => invalidate());
  watch(
    visible,
    (active) => {
      if (active && dirty) void load();
      else if (!active && loading.value) {
        seq++;
        loading.value = false;
        dirty = true;
      }
    },
    { immediate: true },
  );
  onBeforeUnmount(() => seq++);
  return { data, windowRange, loading, error, refresh: () => invalidate(true) };
}
