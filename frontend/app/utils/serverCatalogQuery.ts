import type { QueryTemplate, WhereQueryItemGroup } from "v-nuxt-ui/types";

// Keep the Server constraint outside user filters, including OR condition groups.
export function serverCatalogQuery<T>(
  query: QueryTemplate<T>,
  serverId: number,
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
      items: [{ field: "serverId", opr: "eq", value: serverId }],
      groups: query.whereQuery
        ? [{ ...clean(query.whereQuery), andOr: "and" }]
        : [],
    },
  };
}
