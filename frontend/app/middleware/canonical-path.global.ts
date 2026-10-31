// Static hosting adds a trailing slash; keep menu selection and branch expansion
// on the same canonical paths used by in-app navigation.
export default defineNuxtRouteMiddleware((to) => {
  if (to.path !== "/" && to.path.endsWith("/")) {
    return navigateTo(
      { path: to.path.replace(/\/+$/, ""), query: to.query, hash: to.hash },
      { replace: true },
    );
  }
});
