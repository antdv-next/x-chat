/// <reference types="vite/client" />
declare module "*.vue" {
  import type { DefineComponent } from "vue";
  const component: DefineComponent<object, object, any>;
  export default component;
}
declare module "virtual:iconify-lucide" {
  import type { IconifyJSON } from "@iconify/vue";
  const collection: IconifyJSON;
  export default collection;
}
declare module "virtual:iconify-catppuccin" {
  import type { IconifyJSON } from "@iconify/vue";
  const collection: IconifyJSON;
  export default collection;
}
