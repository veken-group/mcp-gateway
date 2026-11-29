// The table dispatcher manages loading but leaves rejected actions uncaught.
export function withRowErrorToast<T>(action: (row: T) => Promise<void>) {
  const toast = useToast();
  return async (row: T) => {
    try {
      await action(row);
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      toast.add({ title: "操作失败", description: message, color: "error" });
    }
  };
}
