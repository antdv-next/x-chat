<script setup lang="ts">
import { indentWithTab } from "@codemirror/commands";
import { syntaxHighlighting } from "@codemirror/language";
import { Compartment, EditorState, StateEffect, StateField, type Extension } from "@codemirror/state";
import { oneDarkHighlightStyle } from "@codemirror/theme-one-dark";
import { Decoration, EditorView, keymap, type DecorationSet } from "@codemirror/view";
import { basicSetup } from "codemirror";
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import type { EditorJumpTarget } from "../workspaceEditor";

const props = defineProps<{
  modelValue: string;
  filename: string;
  dark: boolean;
  jumpTarget?: EditorJumpTarget | null;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: string];
  save: [];
  cursor: [info: { line: number; col: number; lines: number }];
}>();

const hostRef = ref<HTMLDivElement | null>(null);
let view: EditorView | null = null;
const langComp = new Compartment();
const themeComp = new Compartment();
let syncingFromProp = false;
let lastAppliedJumpSeq = -1;
let highlightClearTimer: ReturnType<typeof setTimeout> | null = null;
let jumpSettleTimer: ReturnType<typeof setTimeout> | null = null;

// Temporary line-flash decoration when jumping from search results or file links.
const setJumpLineEffect = StateEffect.define<number | null>();
const jumpLineDeco = Decoration.line({ class: "cm-jump-highlight" });
const jumpLineField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(decos, tr) {
    decos = decos.map(tr.changes);
    for (const e of tr.effects) {
      if (e.is(setJumpLineEffect)) {
        if (e.value == null || e.value < 0 || e.value > tr.state.doc.length) {
          decos = Decoration.none;
        } else {
          const line = tr.state.doc.lineAt(e.value);
          decos = Decoration.set([jumpLineDeco.range(line.from)]);
        }
      }
    }
    return decos;
  },
  provide: (f) => EditorView.decorations.from(f),
});

let langLoadSeq = 0;
const loadedLanguages = new Map<string, Extension>();

async function loadLanguageFor(filename: string): Promise<Extension> {
  const lower = filename.toLowerCase();
  const ext = lower.includes(".") ? lower.split(".").pop() || "" : "";
  const cached = loadedLanguages.get(ext);
  if (cached) return cached;
  let loaded: Extension = [];
  switch (ext) {
    case "ts":
    case "mts":
    case "cts": {
      const { javascript } = await import("@codemirror/lang-javascript");
      loaded = javascript({ typescript: true });
      break;
    }
    case "tsx": {
      const { javascript } = await import("@codemirror/lang-javascript");
      loaded = javascript({ typescript: true, jsx: true });
      break;
    }
    case "js":
    case "mjs":
    case "cjs": {
      const { javascript } = await import("@codemirror/lang-javascript");
      loaded = javascript();
      break;
    }
    case "jsx": {
      const { javascript } = await import("@codemirror/lang-javascript");
      loaded = javascript({ jsx: true });
      break;
    }
    case "vue": {
      const { vue } = await import("@codemirror/lang-vue");
      loaded = vue();
      break;
    }
    case "go": {
      const { go } = await import("@codemirror/lang-go");
      loaded = go();
      break;
    }
    case "json":
    case "jsonc":
    case "json5": {
      const { json } = await import("@codemirror/lang-json");
      loaded = json();
      break;
    }
    case "md":
    case "markdown":
    case "mdx": {
      const { markdown } = await import("@codemirror/lang-markdown");
      loaded = markdown();
      break;
    }
    case "css":
    case "scss":
    case "sass":
    case "less": {
      const { css } = await import("@codemirror/lang-css");
      loaded = css();
      break;
    }
    case "html":
    case "htm": {
      const { html } = await import("@codemirror/lang-html");
      loaded = html();
      break;
    }
    case "yaml":
    case "yml": {
      const { yaml } = await import("@codemirror/lang-yaml");
      loaded = yaml();
      break;
    }
    case "py":
    case "pyi": {
      const { python } = await import("@codemirror/lang-python");
      loaded = python();
      break;
    }
    case "rs": {
      const { rust } = await import("@codemirror/lang-rust");
      loaded = rust();
      break;
    }
    case "sql": {
      const { sql } = await import("@codemirror/lang-sql");
      loaded = sql();
      break;
    }
    case "xml":
    case "svg":
    case "plist": {
      const { xml } = await import("@codemirror/lang-xml");
      loaded = xml();
      break;
    }
    default:
      return [];
  }
  loadedLanguages.set(ext, loaded);
  return loaded;
}

function applyLanguage(filename: string) {
  const seq = ++langLoadSeq;
  void loadLanguageFor(filename)
    .then((ext) => {
      if (!view || seq !== langLoadSeq) return;
      view.dispatch({ effects: langComp.reconfigure(ext) });
    })
    .catch(() => {});
}

function buildChromeTheme(dark: boolean): Extension {
  return EditorView.theme(
    {
      "&": {
        height: "100%",
        maxHeight: "100%",
        minHeight: "0",
        overflow: "hidden",
        fontSize: "12.5px",
        backgroundColor: "transparent",
        color: dark ? "#d8dee9" : "var(--text)",
      },
      ".cm-scroller": {
        flex: "1 1 auto",
        minHeight: "0",
        height: "100%",
        fontFamily: "var(--mono)",
        lineHeight: "1.66",
        overflow: "auto !important",
        overscrollBehavior: "contain",
      },
      ".cm-content": {
        padding: "10px 0",
        caretColor: "var(--text)",
      },
      ".cm-cursor, .cm-dropCursor": {
        borderLeftColor: "var(--text)",
      },
      ".cm-line": {
        padding: "0 14px",
      },
      ".cm-gutters": {
        position: "sticky",
        left: "0",
        zIndex: "20",
        backgroundColor: "var(--modal-bg) !important",
        color: "var(--text-3)",
        borderRight: "1px solid var(--border) !important",
        minWidth: "44px",
      },
      ".cm-lineNumbers .cm-gutterElement": {
        padding: "0 8px 0 12px",
        fontSize: "11.5px",
      },
      ".cm-foldGutter .cm-gutterElement": {
        padding: "0 6px 0 2px",
        color: "var(--text-3)",
      },
      ".cm-activeLine": {
        backgroundColor: dark ? "rgba(255, 255, 255, 0.032)" : "rgba(15, 23, 42, 0.032)",
      },
      ".cm-jump-highlight": {
        backgroundColor: dark ? "rgba(251, 191, 36, 0.16)" : "rgba(217, 119, 6, 0.14)",
        transition: "background-color 0.35s ease",
      },
      ".cm-activeLineGutter": {
        backgroundColor: "transparent",
        color: "var(--text-2)",
      },
      "&.cm-focused": {
        outline: "none",
      },
      "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection":
        {
          backgroundColor: dark ? "rgba(148, 163, 184, 0.24)" : "rgba(15, 23, 42, 0.13)",
        },
      ".cm-matchingBracket": {
        backgroundColor: dark ? "rgba(255, 255, 255, 0.1)" : "rgba(15, 23, 42, 0.08)",
        outline: `1px solid ${dark ? "rgba(255, 255, 255, 0.18)" : "rgba(15, 23, 42, 0.16)"}`,
        borderRadius: "2px",
      },
      ".cm-panels": {
        backgroundColor: "var(--surface-strong)",
        color: "var(--text)",
        borderTop: "1px solid var(--border)",
      },
      ".cm-textfield": {
        backgroundColor: "var(--surface-2)",
        color: "var(--text)",
        border: "1px solid var(--border)",
        borderRadius: "5px",
      },
      ".cm-button": {
        backgroundImage: "none",
        backgroundColor: "var(--hover)",
        color: "var(--text)",
        border: "1px solid var(--border)",
        borderRadius: "5px",
      },
    },
    { dark },
  );
}

const darkChrome = buildChromeTheme(true);
const lightChrome = buildChromeTheme(false);

function themeFor(dark: boolean): Extension {
  return dark ? [syntaxHighlighting(oneDarkHighlightStyle), darkChrome] : [lightChrome];
}

function emitCursor(state: EditorState) {
  const pos = state.selection.main.head;
  const line = state.doc.lineAt(pos);
  emit("cursor", {
    line: line.number,
    col: pos - line.from + 1,
    lines: state.doc.lines,
  });
}

function centerPositionInView(pos: number, keepLeftZero: boolean, dispatchScroll = true) {
  if (!view) return;
  const scroller = view.scrollDOM;
  if (!scroller || scroller.clientHeight <= 0) return;

  const block = view.lineBlockAt(pos);
  const desiredTop = Math.max(0, block.top - scroller.clientHeight / 2 + block.height / 2);
  if (Math.abs(scroller.scrollTop - desiredTop) > 24) {
    scroller.scrollTop = desiredTop;
  }
  if (keepLeftZero) {
    scroller.scrollLeft = 0;
  }
  if (dispatchScroll) {
    const curView = view;
    requestAnimationFrame(() => {
      if (!curView || curView !== view) return;
      curView.dispatch({
        effects: EditorView.scrollIntoView(pos, {
          y: "center",
          x: keepLeftZero ? "start" : "nearest",
        }),
      });
    });
  }
}

function applyJumpIfNeeded() {
  const target = props.jumpTarget;
  if (!view || !target || target.seq === lastAppliedJumpSeq) return;
  const doc = view.state.doc;
  if (doc.length === 0 && target.line > 1) return;
  lastAppliedJumpSeq = target.seq;

  const lineNum = Math.max(1, Math.min(target.line, doc.lines));
  const lineInfo = doc.line(lineNum);
  const colOffset = Math.max(0, (target.column ?? 1) - 1);
  const from = Math.min(lineInfo.from + colOffset, lineInfo.to);
  const to = target.length && target.length > 0 ? Math.min(from + target.length, lineInfo.to) : from;
  const keepLeftZero = colOffset < 36;

  view.dispatch({
    selection: { anchor: from, head: to },
    effects: [
      EditorView.scrollIntoView(from, {
        y: "center",
        x: keepLeftZero ? "start" : "nearest",
      }),
      setJumpLineEffect.of(lineInfo.from),
    ],
  });
  emitCursor(view.state);

  // CodeMirror 6 starts with an estimated height map on mount and native windows
  // may still be settling their initial frame size; verify & re-center once layout settles.
  view.requestMeasure({
    read: () => null,
    write: () => centerPositionInView(from, keepLeftZero),
  });

  if (jumpSettleTimer) clearTimeout(jumpSettleTimer);
  jumpSettleTimer = setTimeout(() => {
    jumpSettleTimer = null;
    if (!view || lastAppliedJumpSeq !== target.seq) return;
    centerPositionInView(from, keepLeftZero);
  }, 120);

  if (highlightClearTimer) clearTimeout(highlightClearTimer);
  highlightClearTimer = setTimeout(() => {
    highlightClearTimer = null;
    view?.dispatch({ effects: setJumpLineEffect.of(null) });
  }, 1800);
}

onMounted(() => {
  if (!hostRef.value) return;
  const saveKeymap = keymap.of([
    {
      key: "Mod-s",
      run: () => {
        emit("save");
        return true;
      },
    },
    indentWithTab,
  ]);

  const updateListener = EditorView.updateListener.of((u) => {
    if (u.docChanged && !syncingFromProp) {
      emit("update:modelValue", u.state.doc.toString());
    }
    if (u.selectionSet || u.docChanged) {
      emitCursor(u.state);
    }
  });

  view = new EditorView({
    state: EditorState.create({
      doc: props.modelValue,
      extensions: [
        basicSetup,
        saveKeymap,
        updateListener,
        jumpLineField,
        langComp.of([]),
        themeComp.of(themeFor(props.dark)),
      ],
    }),
    parent: hostRef.value,
  });

  applyLanguage(props.filename);
  emitCursor(view.state);
  requestAnimationFrame(() => applyJumpIfNeeded());
});

watch(
  () => props.modelValue,
  (next) => {
    if (!view) return;
    const current = view.state.doc.toString();
    if (next !== current) {
      syncingFromProp = true;
      view.dispatch({
        changes: { from: 0, to: current.length, insert: next },
      });
      syncingFromProp = false;
      emitCursor(view.state);
    }
    requestAnimationFrame(() => applyJumpIfNeeded());
  },
);

watch(
  () => props.jumpTarget?.seq,
  () => {
    requestAnimationFrame(() => applyJumpIfNeeded());
  },
);

watch(
  () => props.filename,
  (next) => {
    applyLanguage(next);
  },
);

watch(
  () => props.dark,
  (next) => {
    view?.dispatch({ effects: themeComp.reconfigure(themeFor(next)) });
  },
);

onBeforeUnmount(() => {
  if (highlightClearTimer) clearTimeout(highlightClearTimer);
  if (jumpSettleTimer) clearTimeout(jumpSettleTimer);
  view?.destroy();
  view = null;
});
</script>

<template>
  <div ref="hostRef" class="flex-1 w-full h-full min-h-0 overflow-hidden select-text" />
</template>
