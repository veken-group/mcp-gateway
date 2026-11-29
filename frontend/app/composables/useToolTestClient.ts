/** A local error belongs to the test panel; business tool calls are never retried. */
export function useToolTestClient() {
  return async function request<T>(
    path: string,
    options: {
      method?: "GET" | "POST" | "PUT" | "DELETE";
      body?: Record<string, unknown>;
      query?: Record<string, string | number>;
      signal?: AbortSignal;
      timeout?: number;
    } = {},
  ): Promise<T> {
    const deadline = options.timeout
      ? AbortSignal.timeout(options.timeout)
      : undefined;
    const signal =
      options.signal && deadline
        ? AbortSignal.any([options.signal, deadline])
        : options.signal ?? deadline;
    const normalizedPath = `/api/v1/${path.replace(/^\//, "")}`;
    const params = new URLSearchParams();
    if (options.query) {
      for (const [key, value] of Object.entries(options.query)) {
        if (value !== undefined && value !== null) {
          params.set(key, String(value));
        }
      }
    }
    const queryString = params.toString();
    const targetUrl = queryString
      ? `${normalizedPath}?${queryString}`
      : normalizedPath;
    const headers = new Headers({ Accept: "application/json" });
    if (options.body !== undefined) {
      headers.set("Content-Type", "application/json");
    }
    const response = await fetch(targetUrl, {
      method: options.method ?? (options.body === undefined ? "GET" : "POST"),
      headers,
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
      signal,
    });
    if (response.status === 204 && response.ok) {
      return undefined as T;
    }
    const envelope = await response.json().catch(() => null);
    if (response.status >= 400 || !envelope?.success) {
      throw new Error(
        envelope?.error?.message || envelope?.message || "请求失败",
      );
    }
    return envelope.data as T;
  };
}
