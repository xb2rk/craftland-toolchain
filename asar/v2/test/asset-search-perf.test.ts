import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";

import type { SpecV2 } from "../src/types";

const repoRoot = join(__dirname, "..", "..", "..", "..");
const spec = JSON.parse(
  readFileSync(
    join(repoRoot, "asar", "v2", "catalog", "specs", "ui-asset-search-perf.spec.json"),
    "utf8",
  ),
) as SpecV2;
const patches = spec.targets[0]!.patches;
const bySuffix = (suffix: string) => patches.find((p) => p.id.endsWith(suffix))!;
const delay = (ms: number) => new Promise((r) => setTimeout(r, ms));

interface RegItem {
  scriptName?: string;
  id?: string;
}

function makeResourceContent() {
  const factory = new Function(
    `"use strict"; return class ResourceContent {
       constructor() {
         this.childrenSearchValue = "";
         this.fcSearchApplied = "";
         this.fcVisibleLimit = 80;
         this.currentItem = { children: [] };
         this._dirty = false;
         this.emitted = [];
       }
       setCurrentItemDirty() { this._dirty = true; }
       $emit(...args) { this.emitted.push(args); }
       ${bySuffix("rg-filtered").replace}
       ${bySuffix("rg-search-drag").replace}
       ${bySuffix("rg-set-scriptname").replace}
     }`,
  );
  return factory() as new () => Record<string, unknown> & {
    currentItem: { children: RegItem[] };
    _dirty: boolean;
    emitted: unknown[];
    filteredChildren: RegItem[];
    handleSearchChildren(e: string): void;
    handleListScroll(e: {
      currentTarget: { scrollHeight: number; scrollTop: number; clientHeight: number };
    }): void;
    handleDragStart(e: unknown, idx: number): void;
    handleDragOver(e: unknown): void;
    handleDropReorder(e: { preventDefault(): void }, idx: number): void;
    handleGripKey(e: unknown, idx: number): void;
    handleSetScriptName(e: string, t: unknown): void;
  };
}

test("registration search applies immediately on small lists and matches file paths", async () => {
  const Cls = makeResourceContent();
  const c = new Cls();
  c.currentItem.children = [
    { scriptName: "Alpha" },
    { scriptName: "beta" },
    { scriptName: "Alphabet" },
    { scriptName: "sprite9", refer: { filePath: "Assets/Textures/icon_home.png", fileId: "f1" } },
  ] as unknown as RegItem[];

  c.handleSearchChildren("alp");
  assert.deepEqual(
    c.filteredChildren.map((i) => i.scriptName),
    ["Alpha", "Alphabet"],
    "small lists apply synchronously (no debounce lag)",
  );

  c.handleSearchChildren("icon_");
  assert.deepEqual(
    c.filteredChildren.map((i) => i.scriptName),
    ["sprite9"],
    "search must match asset file paths, not only scriptName",
  );

  c.handleSearchChildren("");
  assert.equal(c.filteredChildren.length, 4, "empty search applies immediately");
});

test("registration search debounces only on large lists", async () => {
  const Cls = makeResourceContent();
  const c = new Cls();
  c.currentItem.children = Array.from({ length: 1500 }, (_, i) => ({ scriptName: `item${i}` }));

  c.handleSearchChildren("item1499");
  assert.equal(
    c.filteredChildren.length,
    80,
    "applied term unchanged until debounce fires (windowed)",
  );
  await delay(220);
  assert.deepEqual(
    c.filteredChildren.map((i) => i.scriptName),
    ["item1499"],
  );
});

test("registration list windows rendering, grows on scroll, and resets when the term changes", () => {
  const Cls = makeResourceContent();
  const c = new Cls();
  c.currentItem.children = Array.from({ length: 250 }, (_, i) => ({ scriptName: `item${i}` }));
  assert.equal(c.filteredChildren.length, 80);

  c.handleListScroll({
    currentTarget: { scrollHeight: 100000, scrollTop: 500, clientHeight: 100 },
  });
  assert.equal(c.filteredChildren.length, 80, "no growth away from bottom");

  const atBottom = { currentTarget: { scrollHeight: 100000, scrollTop: 99950, clientHeight: 100 } };
  c.handleListScroll(atBottom);
  assert.equal(c.filteredChildren.length, 160);
  c.handleListScroll(atBottom);
  c.handleListScroll(atBottom);
  assert.equal(c.filteredChildren.length, 250);

  // Changing the applied term resets the window, so clearing a search never
  // re-renders a grown window all at once (the delete-keystroke lag spike).
  c.handleSearchChildren("item1");
  assert.equal(c.filteredChildren.length, 80, "window resets on term change (111 matches capped)");
  c.handleListScroll(atBottom);
  assert.equal(c.filteredChildren.length, 111);
});

test("assets next-page jumps four pages per probe tick instead of one", () => {
  const factory = new Function(
    `"use strict"; return class AssetsViewer {
       constructor() { this.pageNumber = 1; this.pageSize = 50; this.sortedData = new Array(1500); }
       ${bySuffix("assets-nextpage").replace}
     }`,
  );
  const Cls = factory() as new () => {
    pageNumber: number;
    pageSize: number;
    sortedData: unknown[];
    handleNextPage(): void;
  };
  const c = new Cls();
  c.handleNextPage();
  assert.equal(c.pageNumber, 5);
  c.pageNumber = 30;
  c.handleNextPage();
  assert.equal(c.pageNumber, 30, "no growth past the end");
});

test("drag reorder moves the entry (lenient whole-row drop with insertion line), marks dirty, disabled while searching", () => {
  const Cls = makeResourceContent();
  const c = new Cls();
  c.currentItem.children = [{ scriptName: "a" }, { scriptName: "b" }, { scriptName: "c" }];
  const evt = { preventDefault: () => undefined, dataTransfer: { setData: () => undefined } };

  // Simulate dragover on the bottom half of row 2 -> insert after it.
  const rowEl = {
    style: {} as Record<string, string>,
    getAttribute: (k: string) => (k === "data-fc-row-index" ? "2" : null),
    getBoundingClientRect: () => ({ top: 100, height: 40 }),
  };
  c.handleDragStart(evt, 0);
  c.handleDragOver({ ...evt, clientY: 135, currentTarget: rowEl });
  assert.ok(rowEl.style.boxShadow?.includes("inset 0 -2px"), "drop indicator shows at bottom edge");
  c.handleDropReorder(evt, 2);
  assert.deepEqual(
    c.currentItem.children.map((i) => i.scriptName),
    ["b", "c", "a"],
  );
  assert.equal(c._dirty, true);
  assert.equal(c.emitted?.length, 1);

  // Top-half drop on row 1 inserts before it.
  c.handleDragStart(evt, 2);
  c.handleDragOver({
    ...evt,
    clientY: 105,
    currentTarget: { ...rowEl, getAttribute: () => "1", style: {} },
  });
  c.handleDropReorder(evt, 1);
  assert.deepEqual(
    c.currentItem.children.map((i) => i.scriptName),
    ["b", "a", "c"],
  );

  // Keyboard move via the grip (Alt+Arrow) is precise and search-independent.
  (c as unknown as { _dirty: boolean })._dirty = false;
  c.handleGripKey({ altKey: true, key: "ArrowUp", preventDefault: () => undefined }, 2);
  assert.deepEqual(
    c.currentItem.children.map((i) => i.scriptName),
    ["b", "c", "a"],
  );

  c._dirty = false;
  (c as unknown as { childrenSearchValue: string }).childrenSearchValue = "b";
  c.handleDragStart(evt, 0);
  c.handleDropReorder(evt, 1);
  assert.deepEqual(
    c.currentItem.children.map((i) => i.scriptName),
    ["b", "c", "a"],
    "reorder must be a no-op while a search term is active",
  );
});

test("script-name handler writes the item object, not the filtered index", () => {
  const Cls = makeResourceContent();
  const c = new Cls();
  const first = { scriptName: "first" };
  const second = { scriptName: "second" };
  const third = { scriptName: "third" };
  c.currentItem.children = [first, second, third];
  // Render now passes the item; even if a stale numeric index arrived, the
  // object path must win and touch only that entry.
  c.handleSetScriptName("renamed", second);
  assert.equal(first.scriptName, "first");
  assert.equal(second.scriptName, "renamed");
  assert.equal(third.scriptName, "third");
});

test("assets search keyword commits debounced (200ms), empty commits immediately", async () => {
  const commits: Array<[string, string]> = [];
  const factory = new Function(
    `"use strict"; return class AssetsBar {
       constructor() { this.assetsStore = { CommitProps: (k, v) => this._c.push([k, v]) }; this._c = []; }
       ${bySuffix("assets-debounce").replace}
     }`,
  );
  const Cls = factory() as new () => {
    _c: Array<[string, string]>;
    onKeyWordChange(e: string): void;
  };
  const c = new Cls();
  c.onKeyWordChange("a");
  c.onKeyWordChange("ab");
  assert.deepEqual(c._c, []);
  await delay(280);
  assert.deepEqual(c._c, [["searchKeyword", "ab"]]);
  c.onKeyWordChange("");
  assert.deepEqual(c._c[c._c.length - 1], ["searchKeyword", ""]);
  void commits;
});

test("assets sortedData memoizes decoration+sort until inputs change", () => {
  const dd = { rm: { NAME: "name", TYPE: "type", CTIME: "ctime", SIZE: "size" } };
  const Z = { $t: (s: string) => s };
  const Y = { yO: { FOLDER: "folder" } };
  const factory = new Function(
    "dd",
    "Z",
    "Y",
    `"use strict"; return class AssetsPanel {
       constructor() {
         this.pageNumber = 9;
         this.pageSize = 50;
         this.settings = { sortKey: "name", sortOrder: 1 };
         this.fileNodes = [
           { name: "b", type: "x", typeNameLoc: "B", gfile: { GetSize: () => 2, GetLastModifiedTime: () => 2 } },
           { name: "a", type: "x", typeNameLoc: "A", gfile: { GetSize: () => 1, GetLastModifiedTime: () => 1 } },
         ];
       }
       ${bySuffix("assets-sorted").replace}
     }`,
  );
  const Cls = factory(dd, Z, Y) as new () => {
    pageNumber: number;
    settings: { sortKey: string; sortOrder: number };
    fileNodes: Array<{ name: string }>;
    sortedData: Array<{ name: string }>;
  };
  const c = new Cls();
  const first = c.sortedData;
  // Stock convention: sortOrder=1 multiplies the comparator by -1 (descending).
  assert.deepEqual(
    first.map((n) => n.name),
    ["b", "a"],
  );
  assert.equal(c.pageNumber, 1, "page reset happens on cache miss");

  c.pageNumber = 7;
  const second = c.sortedData;
  assert.equal(second, first, "second access must return the cached array");
  assert.equal(c.pageNumber, 7, "cache hit must not reset the page again");

  c.settings.sortOrder = -1;
  const third = c.sortedData;
  assert.notEqual(third, first);
  assert.deepEqual(
    third.map((n) => n.name),
    ["a", "b"],
  );
});
