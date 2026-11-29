import type { QueryMetadata, QueryRequest, QueryResult, ResourcePermission } from "v-nuxt-ui/infra";
import type { VColumn } from "v-nuxt-ui/types";

export interface ResourceTableSource<T> {
  query: (query: QueryRequest, signal?: AbortSignal) => Promise<QueryResult<T>>;
  metadata: (signal?: AbortSignal) => Promise<QueryMetadata>;
  permissions: (signal?: AbortSignal) => Promise<ResourcePermission>;
  delete?: (id: number) => Promise<void>;
  batchDelete?: (ids: number[]) => Promise<void>;
  exportAll?: (
    query: QueryRequest,
    onItem: (item: T) => void,
    signal?: AbortSignal,
  ) => Promise<number>;
}

export type FilterChoiceItem = {
  label: string;
  value: string | number | boolean;
};

export function extractFilterChoices<T>(
  columns: VColumn<T>[],
): Record<string, FilterChoiceItem[]> {
  const choices: Record<string, FilterChoiceItem[]> = {};
  for (const col of columns) {
    const key = "accessorKey" in col ? String(col.accessorKey) : undefined;
    const items = col.filterOption?.items;
    if (key && Array.isArray(items) && items.length) {
      choices[key] = items.map((item) => ({
        label: String(item.label ?? item.value),
        value: item.value as string | number | boolean,
      }));
    }
  }
  return choices;
}

export function seedInitialColumnVisibility<T>(
  settingsKey: string,
  columns: VColumn<T>[],
) {
  if (!import.meta.client) return;
  const storageKey = `v:resource-table:${settingsKey}`;
  try {
    if (window.localStorage.getItem(storageKey) !== null) return;
    const visibility: Record<string, boolean> = {};
    let hasHidden = false;
    for (const col of columns) {
      if (col.initHide && "accessorKey" in col && col.accessorKey) {
        visibility[String(col.accessorKey)] = false;
        hasHidden = true;
      }
    }
    if (hasHidden) {
      window.localStorage.setItem(
        storageKey,
        JSON.stringify({
          visibility,
          pinning: { left: [], right: [] },
          order: [],
          sizing: {},
        }),
      );
    }
  } catch {
    // Ignore storage failures.
  }
}
