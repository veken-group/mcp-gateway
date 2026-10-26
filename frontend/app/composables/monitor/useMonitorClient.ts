/** Preserve API auth, but let each panel display one local error instead of global toasts. */
export function useMonitorClient() {
  const api = useNuxtApp().$api;
  return async function request<T>(
    path: string,
    body?: Record<string, unknown>,
  ): Promise<T> {
    return await api<T>(path, {
      method: body === undefined ? "GET" : "POST",
      body,
      retry: 0,
      onRequestError() {
        /* The panel owns its retry action. */
      },
      onResponse({ response }) {
        const envelope = response._data;
        if (response.status >= 400)
          throw new Error(
            `${response.status} ${envelope?.message || response.statusText}`,
          );
        if (!envelope?.success)
          throw new Error(envelope?.message || "数据读取失败");
        response._data = envelope.data;
      },
    });
  };
}
