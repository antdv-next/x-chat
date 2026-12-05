<script lang="ts">
import { defineComponent, h, type VNode } from "vue";
import { renderFileIcon } from "../fileIcons";
import { activeWorkspaceCwd, resolveWorkspaceRelPath } from "../store";

function hasImageNode(nodes: VNode[]): boolean {
  for (const n of nodes) {
    if (n.type === "img") return true;
    if (Array.isArray(n.children) && hasImageNode(n.children as VNode[])) return true;
  }
  return false;
}

/**
 * Renders markdown links: workspace-relative/local file links appear as
 * lightweight inline document chips with file icons (clicking still goes
 * through App.vue's global anchor handler to open the file preview), while
 * external URLs keep standard link styling.
 */
export default defineComponent({
  name: "LinkBlock",
  inheritAttrs: false,
  setup(_, { attrs, slots }) {
    return () => {
      const href = typeof attrs.href === "string" ? attrs.href : "";
      const title = typeof attrs.title === "string" ? attrs.title : undefined;
      const target = typeof attrs.target === "string" ? attrs.target : undefined;
      const rel = typeof attrs.rel === "string" ? attrs.rel : undefined;
      const children = slots.default?.() ?? [];

      const cwd = activeWorkspaceCwd.value;
      const relPath = href && cwd && !hasImageNode(children) ? resolveWorkspaceRelPath(href, cwd) : null;

      if (relPath) {
        return h(
          "a",
          {
            href,
            title: title || relPath,
            class: "xc-md-doc-chip",
          },
          [renderFileIcon(relPath, false, false, 13.5), h("span", { class: "truncate" }, children)],
        );
      }

      return h(
        "a",
        {
          href: href || undefined,
          title,
          target,
          rel,
        },
        children,
      );
    };
  },
});
</script>
