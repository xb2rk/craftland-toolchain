import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";

import type { SpecV2 } from "../src/types";

const repoRoot = join(__dirname, "..", "..", "..", "..");

interface FakeLog {
  id: number;
  type: number;
  category: string;
  content: string;
  locTextParams?: unknown;
}

interface FakeLogInfo {
  logsQueue: FakeLog[];
  viewCount: number;
  searchKeyword: string;
  selectedCategoryFilters: string[];
  categoryVersion: number;
  filterCategory(e: FakeLog): boolean;
  getLogs(): { logs: FakeLog[]; logSize: Record<number, number> };
  isMatchLog(e: FakeLog): boolean;
}

/**
 * Instantiate the transformed LogInfo methods taken verbatim from the
 * catalog spec (ED copy, new-baseline variant) in a tiny harness class.
 * Aliases in the minified text: `a` = FY enum, `r` = i18n module.
 */
function makeLogInfoClass(): new () => FakeLogInfo {
  const spec = JSON.parse(
    readFileSync(
      join(repoRoot, "asar", "v2", "catalog", "specs", "ui-log-panel-perf.spec.json"),
      "utf8",
    ),
  ) as SpecV2;
  const edTarget = spec.targets.find((t) => t.selector.value === "common~ED")!;
  const getLogs = edTarget.patches.find((p) => p.id.endsWith("getlogs"))!;
  const isMatch = edTarget.patches.find((p) => p.id.endsWith("ismatch"))!;
  const a = { INFO: 1, WARNING: 2, ERROR: 3 };
  const r = { $t: (s: string) => s };
  const factory = new Function(
    "a",
    "r",
    `"use strict"; return class LogInfo {
       constructor() {
         this.logsQueue = [];
         this.viewCount = 20;
         this.searchKeyword = "";
         this.selectedCategoryFilters = [];
         this.categoryVersion = 0;
       }
       filterCategory(e) {
         if (this.selectedCategoryFilters.length <= 0) return true;
         return this.selectedCategoryFilters.includes(e.category);
       }
       ${getLogs.replace}
       ${isMatch.replace}
     }`,
  );
  return factory(a, r) as new () => FakeLogInfo;
}

function pushLogs(info: FakeLogInfo, count: number, startId = 1): void {
  for (let i = 0; i < count; i++) {
    const id = startId + i;
    info.logsQueue.push({
      id,
      type: id % 3 === 0 ? 3 : id % 3 === 2 ? 2 : 1,
      category: "system",
      content: `hello ${id}`,
    });
  }
}

test("transformed getLogs caches filtered results and respects viewCount slicing", () => {
  const Cls = makeLogInfoClass();
  const info = new Cls();
  pushLogs(info, 5);

  info.viewCount = 3;
  const first = info.getLogs();
  assert.equal(first.logs.length, 3);
  assert.equal(first.logs[0]!.id, 1);
  assert.equal(first.logSize[1] + first.logSize[2] + first.logSize[3], 5);

  // Same inputs -> cached full list, different slice.
  info.viewCount = 5;
  const second = info.getLogs();
  assert.equal(second.logs.length, 5);
  assert.equal(second.logs[4]!.id, 5);

  // Appending a log changes the key (length + tail id) -> recompute.
  pushLogs(info, 1, 6);
  info.viewCount = 20;
  const third = info.getLogs();
  assert.equal(third.logs.length, 6);
  assert.equal(third.logs[5]!.id, 6);

  // Search narrows through the cached-translation matcher.
  info.searchKeyword = "hello 4";
  const filtered = info.getLogs();
  assert.deepEqual(
    filtered.logs.map((l) => l.id),
    [4],
  );
  assert.equal(filtered.logSize[1] + filtered.logSize[2] + filtered.logSize[3], 1);
});

test("transformed isMatchLog caches translated text per log object", () => {
  const Cls = makeLogInfoClass();
  const info = new Cls();
  const log: FakeLog = { id: 1, type: 1, category: "system", content: "Needle Here" };
  info.searchKeyword = "needle";
  assert.equal(info.isMatchLog(log), true);
  info.searchKeyword = "absent";
  assert.equal(info.isMatchLog(log), false);
  info.searchKeyword = "needle here";
  assert.equal(info.isMatchLog(log), true);
});
