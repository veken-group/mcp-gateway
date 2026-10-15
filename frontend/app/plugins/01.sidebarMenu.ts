import { globalBizMenus } from "~/constants/menus";

export default defineNuxtPlugin(() => {
  setGlobalSidebarMenus({
    constantMenus: [],
    bizMenus: globalBizMenus,
    menuMode: "static",
  });
});
