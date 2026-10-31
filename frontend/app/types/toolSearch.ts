export interface SearchDescriptions {
  search: string;
  describe: string;
  execute: string;
}
export interface SearchSettings {
  version: number;
  toolGenerationEnabled: boolean;
  entryGenerationEnabled: boolean;
  searchRerankEnabled: boolean;
  searchRerankThinking?: "" | "disabled" | "enabled";
  embedding: { baseURL: string; model: string };
  generation: { baseURL: string; model: string };
  hasEmbeddingKey: boolean;
  hasGenerationKey: boolean;
}
export interface SearchEntry {
  enabled: boolean;
  scope: string;
  version: number;
  mode: "direct" | "search";
  label: string;
  path: string;
  published: SearchDescriptions;
  draft: SearchDescriptions;
  defaults: SearchDescriptions;
  effective: SearchDescriptions;
  hasDraft: boolean;
  publishedStale: boolean;
  draftStale: boolean;
  sourceHash: string;
  toolCount: number;
  indexedCount: number;
}
export interface ToolEnrichment {
  purpose: string;
  tags: string[];
  aliases: string[];
}
export interface SearchProfile {
  toolId: number;
  version: number;
  sourceHash: string;
  published: ToolEnrichment;
  draft: ToolEnrichment;
  hasDraft: boolean;
  publishedStale: boolean;
  draftStale: boolean;
}
export interface ToolSearchResult {
  tools: {
    name: string;
    server: string;
    description: string;
    score: number;
    readOnly?: boolean;
  }[];
  reranked?: boolean;
  uncertain: boolean;
  warning?: string;
  hint: string;
  hasMore: boolean;
}

export interface ToolSearchIndex {
  toolId: number;
  configured: boolean;
  available: boolean;
  indexed: boolean;
  stale: boolean;
  updatedAt: string | null;
}
