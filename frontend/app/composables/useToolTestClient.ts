/** A local error belongs to the test panel; business tool calls are never retried. */
export function useToolTestClient() {
  const api = useNuxtApp().$api;
  return async function request<T>(
    path: string,
    options: {
      method?: "GET" | "POST" | "PUT" | "DELETE";
      body?: Record<string, unknown>;
      query?: Record<string, string | number>;
      signal?: AbortSignal;
    } = {},
  ): Promise<T> {
    return await api<T>(path, {
      ...options,
      retry: 0,
      timeout: 0,
      onRequestError() {},
      onResponse({ response }) {
        const envelope = response._data;
        if (response.status >= 400 || !envelope?.success)
          throw new Error(envelope?.message || "请求失败");
        response._data = envelope.data;
      },
    });
  };
}
