import { useGatewayClient } from "~/composables/useGatewayClient";

/** Preserve API auth, but let each panel display one local error instead of global toasts. */
export function useMonitorClient() {
  const client = useGatewayClient();
  return async function request<T>(
    path: string,
    body?: Record<string, unknown>,
  ): Promise<T> {
    return await client.request<T>(
      path,
      body === undefined ? "GET" : "POST",
      body,
    );
  };
}
