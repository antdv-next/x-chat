import { defineAsyncComponent, defineComponent, h } from "vue";
import type { AsyncComponentLoader, Component } from "vue";
import AsyncSkeleton from "./components/AsyncSkeleton.vue";
import type { AsyncSkeletonVariant } from "./components/AsyncSkeleton.vue";

/**
 * Wraps `defineAsyncComponent` with a themed antdv-next skeleton fallback
 * shown after a short delay (120ms) so cached chunks never flicker while slow
 * first-time loads over LAN/web display a structured skeleton instead of void.
 */
export function defineSkeletonAsyncComponent<T extends Component>(
  loader: AsyncComponentLoader<T>,
  variant: AsyncSkeletonVariant = "panel",
) {
  const Loading = defineComponent({
    name: `AsyncSkeleton_${variant}`,
    setup() {
      return () => h(AsyncSkeleton, { variant });
    },
  });
  return defineAsyncComponent({
    loader,
    loadingComponent: Loading,
    delay: 120,
  });
}
