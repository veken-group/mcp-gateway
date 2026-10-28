import type { QueryTemplate, WhereQueryItemGroup } from "v-nuxt-ui/types";

// Keep the scope constraint outside user filters, including OR condition groups.
export function scopedCatalogQuery<T>(
  query: QueryTemplate<T>,
  field: string,
  value: number | string,
): QueryTemplate<T> {
  function clean(group: WhereQueryItemGroup<T>): WhereQueryItemGroup<T> {
    return {
      andOr: group.andOr,
      items: group.items?.map(
        ({ extraData, whereQuerySection, ...item }) => item,
      ),
      groups: group.groups?.map(clean),
    };
  }
  return {
    pagination: query.pagination,
    orderQuery: query.orderQuery,
    whereQuery: {
      items: [{ field, opr: "eq", value }],
      groups: query.whereQuery
        ? [{ ...clean(query.whereQuery), andOr: "and" }]
        : [],
    },
  };
}

export function serverCatalogQuery<T>(
  query: QueryTemplate<T>,
  serverId: number,
): QueryTemplate<T> {
  return scopedCatalogQuery(query, "serverId", serverId);
}

export function virtualMcpCatalogQuery<T>(
  query: QueryTemplate<T>,
  virtualMcpId: number,
): QueryTemplate<T> {
  return scopedCatalogQuery(query, "virtualMcpId", virtualMcpId);
}
