import { createInfraClient, InfraError } from "v-nuxt-ui/infra";

const client = createInfraClient({ baseURL: "/api/v1" });

export function useGatewayClient() {
  return client;
}

export function extractErrorMessage(err: unknown, fallback = "请求失败") {
  if (err instanceof InfraError) return err.message || fallback;
  if (err instanceof Error) return err.message || fallback;
  return fallback;
}
