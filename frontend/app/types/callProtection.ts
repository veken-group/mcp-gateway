export interface CallProtectionPolicy {
  maxConcurrent: number;
  maxQueued: number;
  queueTimeoutMs: number;
  connectTimeoutMs: number;
  executeTimeoutMs: number;
  totalTimeoutMs: number;
  requestsPerSecond: number;
}
export type CallProtection = Partial<{
  [K in keyof CallProtectionPolicy]: number | null;
}>;
