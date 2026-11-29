import type { Filter, QueryRequest } from "v-nuxt-ui/infra";
import type { ResourceTableSource } from "~/utils/resourceTable";

export function combineFilters(...filters: (Filter | undefined)[]): Filter | undefined {
  const valid = filters.filter((f): f is Filter => Boolean(f));
  if (!valid.length) return undefined;
  if (valid.length === 1) return valid[0];
  return { and: valid };
}

export function scopeQuery(query: QueryRequest, ...conditions: Filter[]): QueryRequest {
  const filter = combineFilters(...conditions, query.filter);
  return filter ? { ...query, filter } : query;
}

export function withScopedSource<T>(
  source: ResourceTableSource<T>,
  getFilters: () => Filter[],
): ResourceTableSource<T> {
  return {
    ...source,
    query: (query: QueryRequest, signal?: AbortSignal) =>
      source.query(scopeQuery(query, ...getFilters()), signal),
    ...(source.exportAll
      ? {
          exportAll: (
            query: QueryRequest,
            onItem: (item: T) => void,
            signal?: AbortSignal,
          ) => source.exportAll!(scopeQuery(query, ...getFilters()), onItem, signal),
        }
      : {}),
  };
}
