<script setup lang="ts">
import { CategorySearch, type CategorySearchOption, type CategorySearchRef, type CategorySearchValue } from "@antdv-next/pro";
import { DeleteOutlined, EditOutlined, PushpinFilled, PushpinOutlined } from "@antdv-next/icons";
import { Icon } from "@iconify/vue";
import { Button, Dropdown, Popover, Tooltip } from "antdv-next";
import { computed, h, nextTick, reactive, ref } from "vue";
import ProviderIcon from "../components/ProviderIcon.vue";
import { COLUMNS, MODES, NOTIFS, STATUS_LABEL, type Column, type Folder, type Mode, type Section, type Session } from "./mock";

const props = defineProps<{ initialMode: Mode }>();

const LIMIT = 4;
const mode = ref<Mode>(props.initialMode);

interface SidebarState {
  tags: CategorySearchValue;
  kw: string;
  searchOpen: boolean;
  active: string | null;
  collapsedSec: Set<string>;
  collapsedFolder: Set<string>;
  showAll: Set<string>;
  archivedFolders: Set<string>;
  bellOpen: boolean;
  unread: number;
}

const states = reactive(new Map<Mode, SidebarState>());
function stateFor(m: Mode): SidebarState {
  let s = states.get(m);
  if (!s) {
    const column = COLUMNS.find((c) => c.mode === m)!;
    s = {
      tags: [],
      kw: "",
      searchOpen: false,
      active: column.sections[0]?.items?.[0]?.sessions[0]?.id ?? column.sections[0]?.sessions?.[0]?.id ?? null,
      collapsedSec: new Set(),
      collapsedFolder: new Set(["notes", "b3", "s3"]),
      showAll: new Set(),
      archivedFolders: new Set(),
      bellOpen: false,
      unread: m === "space" ? 2 : 3,
    };
    states.set(m, s);
  }
  return s;
}

const column = computed<Column>(() => COLUMNS.find((c) => c.mode === mode.value)!);
const st = computed(() => stateFor(mode.value));
const filtering = computed(() => Boolean(st.value.kw.trim() || st.value.tags.length));

const dimOptions = computed<CategorySearchOption[]>(() =>
  column.value.dims.map((d) => ({
    label: d.label,
    value: d.key,
    multiple: true,
    children: d.options.map(([value, label]) => ({ value, label })),
  })),
);

const searchRef = ref<CategorySearchRef | null>(null);

function toggleSearch() {
  st.value.searchOpen = !st.value.searchOpen;
  if (st.value.searchOpen) nextTick(() => searchRef.value?.focus());
}

function matches(sess: Session): boolean {
  const s = st.value;
  const kw = s.kw.trim().toLowerCase();
  if (kw && !sess.title.toLowerCase().includes(kw)) return false;
  for (const tag of s.tags) {
    const dim = column.value.dims.find((d) => d.key === tag.key);
    if (!dim?.field) continue;
    const values = Array.isArray(tag.value) ? tag.value.map(String) : [String(tag.value)];
    if (!values.includes(String(sess[dim.field]))) return false;
  }
  return true;
}

const pinnedFirst = (list: Session[]) =>
  [...list].sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)));

function folderSessions(folder: Folder): Session[] {
  return pinnedFirst(folder.sessions.filter(matches));
}

function visibleFolders(sec: Section): Folder[] {
  return (sec.items ?? []).filter((f) => !filtering.value || folderSessions(f).length > 0);
}

function sectionCount(sec: Section): number {
  return sec.kind === "folders"
    ? visibleFolders(sec).reduce((n, f) => n + folderSessions(f).length, 0)
    : pinnedFirst((sec.sessions ?? []).filter(matches)).length;
}

const isSecCollapsed = (sec: Section) => !filtering.value && st.value.collapsedSec.has(sec.key);
function toggleSec(sec: Section) {
  const set = st.value.collapsedSec;
  if (set.has(sec.key)) set.delete(sec.key);
  else set.add(sec.key);
}

const isFolderOpen = (folder: Folder) => filtering.value || !st.value.collapsedFolder.has(folder.id);
function toggleFolder(folder: Folder) {
  const set = st.value.collapsedFolder;
  if (set.has(folder.id)) set.delete(folder.id);
  else set.add(folder.id);
}

function collapseAll(sec: Section) {
  const anyOpen = (sec.items ?? []).some((f) => !st.value.collapsedFolder.has(f.id));
  for (const f of sec.items ?? []) {
    if (anyOpen) st.value.collapsedFolder.add(f.id);
    else st.value.collapsedFolder.delete(f.id);
  }
  st.value.collapsedSec.delete(sec.key);
}

const isLimited = (folder: Folder) => !filtering.value && !st.value.showAll.has(folder.id) && folderSessions(folder).length > LIMIT;
function shownSessions(folder: Folder) {
  const list = folderSessions(folder);
  return isLimited(folder) ? list.slice(0, LIMIT) : list;
}
function toggleMore(folder: Folder) {
  const set = st.value.showAll;
  if (set.has(folder.id)) set.delete(folder.id);
  else set.add(folder.id);
}

function toggleArchived(folder: Folder) {
  const set = st.value.archivedFolders;
  if (set.has(folder.id)) set.delete(folder.id);
  else set.add(folder.id);
}

function pill(status: Session["status"]) {
  if (status !== "need" && status !== "run" && status !== "err" && status !== "unseen") return null;
  return { cls: status === "unseen" ? "ok" : status, label: STATUS_LABEL[status] };
}

const folderMenu = {
  items: [
    { key: "rename", label: "重命名" },
    { key: "archive", label: "归档" },
    { type: "divider" as const },
    { key: "delete", label: "删除", danger: true },
  ],
};

const lucideIcon = (icon: `lucide:${string}`, size = 14) => h(Icon, { icon, width: size, height: size });

function sessMenu(sess: Session) {
  const item = (key: string, icon: () => unknown, label: string, danger = false) => ({
    key,
    danger,
    label: h("span", { class: "menu-item" }, [
      h("span" as never, { class: ["menu-icon", { "menu-icon-danger": danger }] }, [icon() as never]),
      label,
    ]),
  });
  return {
    items: [
      item("pin", () => (sess.pinned ? h(PushpinFilled) : h(PushpinOutlined)), sess.pinned ? "取消置顶" : "置顶"),
      item("rename", () => h(EditOutlined), "重命名"),
      item("archive", () => lucideIcon("lucide:archive-arrow-down", 13), "归档"),
      item("select", () => lucideIcon("lucide:square-check", 13), "多选"),
      { type: "divider" as const },
      item("delete", () => h(DeleteOutlined), "删除对话", true),
    ],
  };
}
</script>

<template>
  <div class="win">
    <div class="lights"><i /><i /><i /></div>
    <div class="sb">
      <div class="sb-titlebar">
        <div class="modes">
          <Tooltip v-for="tab in MODES" :key="tab.mode" :title="tab.label">
            <Button type="text" class="mode-btn" :class="{ on: mode === tab.mode }" @click="mode = tab.mode">
              <Icon :icon="tab.icon" :width="15.5" :height="15.5" />
            </Button>
          </Tooltip>
          <span class="vsep" />
          <Tooltip title="收起侧栏">
            <Button type="text" class="mode-btn"><Icon icon="lucide:panel-left-close" :width="15.5" :height="15.5" /></Button>
          </Tooltip>
        </div>
      </div>

      <div class="sb-primary">
        <Button block class="primary-btn">
          <Icon :icon="column.primary.icon" :width="14" :height="14" />
          <span class="primary-label">{{ column.primary.label }}</span>
          <span v-if="column.primary.kbd" class="kbd">{{ column.primary.kbd }}</span>
          <Icon v-else icon="lucide:plus" :width="13" :height="13" class="primary-tail" />
        </Button>
      </div>

      <div class="toolbar">
        <Tooltip title="搜索">
          <Button type="text" class="tb" :class="{ on: st.searchOpen }" @click="toggleSearch">
            <Icon icon="lucide:search" :width="15" :height="15" />
          </Button>
        </Tooltip>
        <Popover v-model:open="st.bellOpen" trigger="click" placement="bottomRight" :arrow="false">
          <template #content>
            <div class="notifs">
              <div class="pop-title">通知</div>
              <div v-for="n in NOTIFS" :key="n.title" class="ntf" @click="st.bellOpen = false">
                <span class="ntf-ic" :class="n.kind"><Icon :icon="n.icon" :width="13" :height="13" /></span>
                <span>
                  <div class="ntf-t">{{ n.title }}</div>
                  <div class="ntf-s">{{ n.sub }}</div>
                </span>
              </div>
              <div class="pop-div" />
              <button class="pop-item" @click="st.unread = 0; st.bellOpen = false">全部标为已读</button>
            </div>
          </template>
          <Button type="text" class="tb">
            <Icon icon="lucide:bell" :width="15" :height="15" />
            <span v-if="st.unread" class="badge">{{ st.unread }}</span>
          </Button>
        </Popover>
        <Tooltip title="归档">
          <Button type="text" class="tb">
            <Icon icon="lucide:archive" :width="15" :height="15" />
            <span class="badge soft">7</span>
          </Button>
        </Tooltip>
      </div>

      <div v-if="st.searchOpen" class="search-row">
        <CategorySearch
          ref="searchRef"
          v-model:value="st.tags"
          v-model:search-value="st.kw"
          :options="dimOptions"
          placeholder="搜索或添加筛选条件…"
          allow-clear
        />
      </div>

      <div class="sb-scroll">
        <template v-for="sec in column.sections" :key="sec.key">
          <div v-if="!(filtering && sectionCount(sec) === 0)" class="sec" :class="{ 'is-open': !isSecCollapsed(sec) }">
            <div class="sec-head" @click="toggleSec(sec)">
              <Icon icon="lucide:chevron-down" :width="11" :height="11" class="chev" />
              <span class="sec-title">{{ sec.title }}</span>
              <span v-if="sec.sub" class="sec-sub">{{ sec.sub }}</span>
              <span class="sec-count">{{ sectionCount(sec) }}</span>
              <span v-if="sec.kind === 'folders'" class="sec-acts" @click.stop>
                <Tooltip title="全部收起">
                  <Button type="text" size="small" class="mini" @click="collapseAll(sec)">
                    <Icon icon="lucide:chevrons-down-up" :width="13" :height="13" />
                  </Button>
                </Tooltip>
                <Tooltip :title="sec.add">
                  <Button type="text" size="small" class="mini">
                    <Icon icon="lucide:plus" :width="13" :height="13" />
                  </Button>
                </Tooltip>
              </span>
            </div>

            <template v-if="!isSecCollapsed(sec)">
              <template v-if="sec.kind === 'folders'">
                <div
                  v-for="folder in visibleFolders(sec)"
                  :key="folder.id"
                  class="folder"
                  :class="{ 'is-open': isFolderOpen(folder), 'icon-lead': !folder.avatar && !folder.stack }"
                >
                  <div class="folder-head" @click="toggleFolder(folder)">
                    <Icon v-if="folder.avatar || folder.stack" icon="lucide:chevron-down" :width="11" :height="11" class="chev" />
                    <span v-if="folder.avatar" class="avwrap">
                      <span class="av" :style="{ background: folder.color }">{{ folder.avatar }}</span>
                      <i v-if="folder.live" class="livedot" :class="folder.live" />
                    </span>
                    <span v-else-if="folder.stack" class="stack">
                      <span v-for="([t, c], i) in folder.stack" :key="i" class="av round" :style="{ background: c }">{{ t }}</span>
                    </span>
                    <Icon
                      v-else
                      :icon="isFolderOpen(folder) ? 'lucide:folder-open' : 'lucide:folder'"
                      :width="14"
                      :height="14"
                      class="folder-ic"
                    />
                    <span class="folder-name">{{ folder.name }}</span>
                    <span class="folder-count">{{ folderSessions(folder).length }}</span>
                    <span class="folder-acts" @click.stop>
                      <Tooltip title="在这里新建对话">
                        <Button type="text" size="small" class="mini"><Icon icon="lucide:plus" :width="12.5" :height="12.5" /></Button>
                      </Tooltip>
                      <Dropdown :menu="folderMenu" :trigger="['click']" placement="bottomRight">
                        <Button type="text" size="small" class="mini"><Icon icon="lucide:ellipsis" :width="12.5" :height="12.5" /></Button>
                      </Dropdown>
                    </span>
                  </div>

                  <div v-if="isFolderOpen(folder)" class="folder-body">
                    <div
                      v-for="sess in shownSessions(folder)"
                      :key="sess.id"
                      class="sess"
                      :class="{ 'is-active': st.active === sess.id, 'is-unread': sess.status === 'unseen' }"
                      @click="st.active = sess.id"
                    >
                      <ProviderIcon :id="sess.agent" :name="sess.agent" :size="13" />
                      <span class="sess-title">{{ sess.title }}</span>
                      <Icon v-if="sess.pinned" icon="lucide:pin" :width="10" :height="10" class="sess-pin" />
                      <span v-if="pill(sess.status)" class="pill" :class="pill(sess.status)!.cls">
                        <i class="dot" />{{ pill(sess.status)!.label }}
                      </span>
                      <span class="sess-time">{{ sess.time }}</span>
                      <span class="sess-acts" @click.stop>
                        <Dropdown :menu="sessMenu(sess)" :trigger="['click']" placement="bottomRight">
                          <Button type="text" size="small" class="mini">
                            <Icon icon="lucide:ellipsis" :width="12.5" :height="12.5" />
                          </Button>
                        </Dropdown>
                      </span>
                    </div>

                    <button v-if="isLimited(folder)" class="more is-center" @click="toggleMore(folder)">展开全部 (还有 {{ folderSessions(folder).length - LIMIT }} 条)</button>
                    <button
                      v-else-if="st.showAll.has(folder.id) && folderSessions(folder).length > LIMIT"
                      class="more is-center"
                      @click="toggleMore(folder)"
                    >收起</button>
                    <button v-if="!folder.sessions.length && !folder.archived?.length" class="more">
                      <Icon icon="lucide:message-square-plus" :width="12.5" :height="12.5" />开始新对话
                    </button>

                    <template v-if="folder.archived?.length">
                      <button class="more" @click="toggleArchived(folder)">
                        <Icon
                          icon="lucide:chevron-down"
                          :width="10"
                          :height="10"
                          class="chev"
                          :class="{ 'is-open': st.archivedFolders.has(folder.id) }"
                        />
                        <Icon icon="lucide:archive" :width="11.5" :height="11.5" />已归档
                        <span class="tail">{{ folder.archived.length }}</span>
                      </button>
                      <template v-if="st.archivedFolders.has(folder.id)">
                        <div v-for="name in folder.archived" :key="name" class="sess is-muted">
                          <Icon icon="lucide:archive" :width="11" :height="11" />
                          <span class="sess-title">{{ name }}</span>
                        </div>
                      </template>
                    </template>
                  </div>
                </div>
              </template>

              <template v-else>
                <div
                  v-for="sess in pinnedFirst((sec.sessions ?? []).filter(matches))"
                  :key="sess.id"
                  class="sess flat"
                  :class="{ 'is-active': st.active === sess.id, 'is-unread': sess.status === 'unseen' }"
                  @click="st.active = sess.id"
                >
                  <ProviderIcon :id="sess.agent" :name="sess.agent" :size="13" />
                  <span class="sess-title">{{ sess.title }}</span>
                  <Icon v-if="sess.pinned" icon="lucide:pin" :width="10" :height="10" class="sess-pin" />
                  <span v-if="pill(sess.status)" class="pill" :class="pill(sess.status)!.cls">
                    <i class="dot" />{{ pill(sess.status)!.label }}
                  </span>
                  <span class="sess-time">{{ sess.time }}</span>
                  <span class="sess-acts" @click.stop>
                    <Dropdown :menu="sessMenu(sess)" :trigger="['click']" placement="bottomRight">
                      <Button type="text" size="small" class="mini">
                        <Icon icon="lucide:ellipsis" :width="12.5" :height="12.5" />
                      </Button>
                    </Dropdown>
                  </span>
                </div>
              </template>
            </template>
          </div>
        </template>

        <div v-if="filtering && column.sections.every((sec) => sectionCount(sec) === 0)" class="empty">
          <Icon icon="lucide:message-square" :width="20" :height="20" />
          <div>没有匹配的会话</div>
          <Button size="small" @click="st.kw = ''; st.tags = []">清空筛选</Button>
        </div>
      </div>

      <div class="sb-foot">
        <span class="host"><i class="dot" />本机</span>
        <span class="foot-sp" />
        <Tooltip title="设置">
          <Button type="text" class="tb"><Icon icon="lucide:settings" :width="15" :height="15" /></Button>
        </Tooltip>
        <Tooltip title="切换主题">
          <Button type="text" class="tb"><Icon icon="lucide:moon" :width="15" :height="15" /></Button>
        </Tooltip>
      </div>
    </div>
  </div>
</template>

<style scoped>
.win {
  position: relative;
  width: 272px;
  height: 780px;
  border-radius: 14px;
  overflow: hidden;
  border: 1px solid var(--border-strong);
  background: var(--bg-sidebar);
  box-shadow: var(--shadow-pop);
}
.lights {
  position: absolute;
  left: 10px;
  top: 18px;
  display: flex;
  gap: 8px;
  z-index: 3;
}
.lights i {
  width: 12px;
  height: 12px;
  border-radius: 50%;
  display: block;
}
.lights i:nth-child(1) {
  background: #ff5f57;
}
.lights i:nth-child(2) {
  background: #febc2e;
}
.lights i:nth-child(3) {
  background: #28c840;
}
.sb {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
}

.sb-titlebar {
  height: 48px;
  flex: none;
  display: flex;
  align-items: center;
  padding: 0 10px 0 76px;
}
.modes {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 2px;
}
.vsep {
  width: 1px;
  height: 14px;
  background: var(--border);
  margin: 0 2px;
  flex: none;
}

/* antd Button overrides for the icon-sized slots */
.mode-btn,
.tb,
.mini {
  min-width: 28px !important;
  width: 28px;
  height: 26px !important;
  padding: 0 !important;
  border-radius: 8px !important;
  color: var(--text-3) !important;
  position: relative;
}
.mode-btn :deep(.ant-btn-icon),
.mode-btn :deep(span) {
  display: grid;
  place-items: center;
}
.mode-btn.on,
.tb.on {
  background: var(--active) !important;
  color: var(--text) !important;
}
.mini {
  width: 22px !important;
  min-width: 22px !important;
  height: 22px !important;
}

.sb-primary {
  padding: 2px 10px 0;
  flex: none;
}
.primary-btn {
  height: 34px !important;
  display: flex !important;
  justify-content: flex-start;
  gap: 8px;
  padding: 0 10px !important;
  border-color: transparent !important;
  background: color-mix(in srgb, var(--text) 4.5%, transparent) !important;
  color: var(--text) !important;
  font-size: 13px !important;
  font-weight: 530 !important;
  border-radius: 9px !important;
}
.primary-btn:hover {
  background: var(--surface) !important;
  border-color: var(--border) !important;
}
.primary-label {
  margin-left: 0;
}
.primary-tail {
  margin-left: auto;
  color: var(--text-3);
}
.kbd {
  margin-left: auto;
  font-family: var(--mono);
  font-size: 10.5px;
  line-height: 15px;
  padding: 0 5px;
  border-radius: 5px;
  border: 1px solid var(--border);
  color: var(--text-3);
}

.toolbar {
  position: relative;
  flex: none;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 4px;
  padding: 6px 10px;
}
.badge {
  position: absolute;
  top: -2px;
  right: -2px;
  box-sizing: border-box;
  min-width: 13px;
  height: 13px;
  padding: 0 3px;
  border-radius: 999px;
  background: var(--err);
  color: #fff;
  font-size: 8.5px;
  line-height: 13px;
  font-weight: 700;
  text-align: center;
  pointer-events: none;
}
.badge.soft {
  background: var(--surface-strong);
  color: var(--text-2);
  box-shadow: inset 0 0 0 1px var(--border);
}

.search-row {
  flex: none;
  padding: 0 10px 8px;
  position: relative;
  z-index: 2;
}

.notifs {
  min-width: 236px;
  margin: -4px;
}
.pop-title {
  padding: 5px 8px 4px;
  font-size: 11px;
  color: var(--text-3);
}
.ntf {
  display: flex;
  gap: 8px;
  padding: 7px 8px;
  border-radius: 8px;
  cursor: pointer;
}
.ntf:hover {
  background: var(--hover);
}
.ntf-ic {
  width: 22px;
  height: 22px;
  border-radius: 7px;
  display: grid;
  place-items: center;
  flex: none;
}
.ntf-ic.need {
  background: var(--warn-soft);
  color: var(--warn);
}
.ntf-ic.ok {
  background: var(--ok-soft);
  color: var(--ok);
}
.ntf-ic.err {
  background: var(--err-soft);
  color: var(--err);
}
.ntf-t {
  font-size: 12px;
  line-height: 17px;
  color: var(--text);
}
.ntf-s {
  font-size: 10.5px;
  line-height: 15px;
  color: var(--text-3);
}
.pop-div {
  height: 1px;
  background: var(--border);
  margin: 4px 6px;
}
.pop-item {
  display: flex;
  align-items: center;
  width: 100%;
  height: 28px;
  padding: 0 8px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--text);
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
}
.pop-item:hover {
  background: var(--hover);
}

.sb-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 2px 10px 12px;
}
.sb-scroll::-webkit-scrollbar {
  width: 8px;
}
.sb-scroll::-webkit-scrollbar-thumb {
  background: transparent;
  border-radius: 8px;
  border: 2px solid transparent;
  background-clip: padding-box;
}
.sb-scroll:hover::-webkit-scrollbar-thumb {
  background: var(--border-strong);
  background-clip: padding-box;
}

.sec + .sec {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px solid var(--border);
}
.sec-head {
  display: flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 6px;
  margin-bottom: 2px;
  border-radius: 7px;
  color: var(--text-3);
  cursor: pointer;
  user-select: none;
  transition: background-color 0.14s var(--ease), color 0.14s var(--ease);
}
.sec-head:hover {
  background: var(--hover);
  color: var(--text-2);
}
.sec-title {
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.04em;
}
.sec-sub {
  font-size: 10.5px;
  opacity: 0.72;
}
.sec-count {
  font-family: var(--mono);
  font-size: 10px;
  opacity: 0.8;
}
.sec-acts {
  margin-left: auto;
  margin-right: -4px;
  display: none;
  gap: 1px;
  align-items: center;
}
.sec-head:hover .sec-count,
.sec-head:hover .sec-sub {
  display: none;
}
.sec-head:hover .sec-acts {
  display: flex;
}
.chev {
  transform: rotate(-90deg);
  transition: transform 0.18s var(--ease);
  color: var(--text-3);
}
.is-open > .sec-head .chev,
.folder.is-open > .folder-head .chev,
.chev.is-open {
  transform: rotate(0deg);
}

.folder {
  margin-top: 2px;
}
.folder-head {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 6px;
  border-radius: 8px;
  color: var(--text-2);
  cursor: pointer;
  transition: background-color 0.14s var(--ease);
}
.folder-head:hover {
  background: var(--hover);
}
.folder-ic {
  color: var(--text-3);
  flex: none;
}
.folder.is-open .folder-ic {
  color: var(--text-2);
}
.folder-name {
  flex: 0 1 auto;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text);
}
.folder-count {
  flex: none;
  font-family: var(--mono);
  font-size: 10.5px;
  color: var(--text-3);
}
.folder-acts {
  margin-left: auto;
  margin-right: -4px;
  display: none;
  gap: 1px;
  align-items: center;
}
.folder-head:hover .folder-count {
  display: none;
}
.folder-head:hover .folder-acts {
  display: flex;
}
.folder-body {
  display: flex;
  flex-direction: column;
  gap: 1px;
  padding: 1px 0 6px;
}
.av {
  width: 20px;
  height: 20px;
  border-radius: 6px;
  display: grid;
  place-items: center;
  flex: none;
  color: #fff;
  font-size: 11px;
  font-weight: 600;
}
.av.round {
  border-radius: 50%;
}
.stack {
  display: flex;
  flex: none;
}
.stack .av {
  margin-left: -6px;
  border: 1.5px solid var(--bg-sidebar);
}
.stack .av:first-child {
  margin-left: 0;
}
.avwrap {
  position: relative;
  flex: none;
  display: grid;
}
.livedot {
  position: absolute;
  right: -2px;
  bottom: -2px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  border: 1.5px solid var(--bg-sidebar);
}
.livedot.need {
  background: var(--warn);
}
.livedot.run {
  background: var(--ok);
}

.sess {
  position: relative;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 6px;
  border-radius: 8px;
  cursor: pointer;
  transition: background-color 0.14s var(--ease), box-shadow 0.14s var(--ease);
}
.sess:hover {
  background: var(--hover);
}
.sess.is-active {
  background: var(--surface);
  box-shadow: inset 0 0 0 1px var(--border), var(--shadow-card);
}
.sess-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
  font-weight: 480;
  line-height: 18px;
  color: var(--text);
}
.sess.is-unread .sess-title {
  font-weight: 620;
}
.sess-pin {
  flex: none;
  color: var(--text-3);
}
.sess-time {
  flex: none;
  width: 26px;
  text-align: right;
  font-family: var(--mono);
  font-size: 10px;
  color: var(--text-3);
  transition: opacity 0.14s var(--ease);
}
.sess:hover .sess-time {
  opacity: 0;
}
.sess-acts {
  position: absolute;
  right: 2px;
  top: 50%;
  transform: translateY(-50%);
  display: flex;
  align-items: center;
  gap: 1px;
  opacity: 0;
  pointer-events: none;
  transition: opacity 0.14s var(--ease);
}
.sess:hover .sess-acts {
  opacity: 1;
  pointer-events: auto;
}
.sess.is-muted {
  padding: 4px 6px;
}
.sess.is-muted .sess-title {
  font-size: 11.5px;
  color: var(--text-3);
}
.pill {
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 15px;
  padding: 0 6px;
  border-radius: 999px;
  background: var(--active);
  color: var(--text-2);
  font-size: 10px;
  font-weight: 560;
}
.dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  flex: none;
  background: currentColor;
}
.pill.need {
  background: var(--warn-soft);
  color: var(--warn);
}
.pill.run {
  background: rgba(56, 189, 248, 0.14);
  color: #0284c7;
}
:root[data-theme="dark"] .pill.run {
  color: #38bdf8;
}
.pill.err {
  background: var(--err-soft);
  color: var(--err);
}
.pill.ok {
  background: var(--ok-soft);
  color: var(--ok);
}
.more {
  display: flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 8px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--text-3);
  font-size: 11px;
  font-weight: 450;
  line-height: 1;
  letter-spacing: 0.01em;
  font-variant-numeric: tabular-nums;
  cursor: pointer;
  text-align: left;
  transition: background-color 0.14s var(--ease), color 0.14s var(--ease);
}
.more.is-center {
  justify-content: center;
  text-align: center;
}
.more:hover {
  background: var(--hover);
  color: var(--text-2);
}
.more .tail {
  margin-left: auto;
  font-family: var(--mono);
  font-size: 10px;
}
.empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 36px 14px;
  text-align: center;
  color: var(--text-3);
  font-size: 12.5px;
}

.sb-foot {
  flex: none;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 8px 10px;
  border-top: 1px solid var(--border);
}
.host {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  box-sizing: border-box;
  height: 26px;
  padding: 0 9px;
  border-radius: 8px;
  border: 1px solid var(--border);
  background: var(--surface-2);
  color: var(--text-2);
  font-size: 11.5px;
  cursor: pointer;
}
.host:hover {
  color: var(--text);
  border-color: var(--border-strong);
}
.host .dot {
  background: var(--ok);
  width: 6px;
  height: 6px;
}
.foot-sp {
  flex: 1;
}
</style>
