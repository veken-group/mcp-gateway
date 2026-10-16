// The table dispatcher manages loading but leaves rejected actions uncaught.
export function withRowErrorToast<T>(action: (row: T) => Promise<void>) {
  const nuxt = useNuxtApp();
  return async (row: T) => {
    try {
      await action(row);
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      nuxt.$errorToast?.("操作失败", message);
    }
  };
}
