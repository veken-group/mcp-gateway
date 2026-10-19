import type { WatchSource } from "vue";

/** Keep hidden tabs idle and coalesce their changes into one refresh on activation. */
export function useLazyTableRefresh(
  active: WatchSource<boolean>,
  revision: WatchSource<unknown>,
  refresh: () => unknown,
) {
  const dirty = ref(false);
  watch(revision, () => {
    dirty.value = true;
  });
  watch(
    [active, dirty],
    ([visible, stale]) => {
      if (!visible || !stale) return;
      dirty.value = false;
      return refresh();
    },
    { flush: "post" },
  );
}
