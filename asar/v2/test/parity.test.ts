import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { findAnchorsInText, renderTemplate } from "../src/anchors";
import { openStock } from "../src/stock";
import type { SpecV2 } from "../src/types";

const repoRoot = join(__dirname, "..", "..", "..", "..");
const oldStock = join(repoRoot, "evidence", "v2", "stock", "app-50f8678c.asar");
const v1Cli = join(repoRoot, "asar", "v1", "dist", "src", "cli.js");
const v2Cli = join(repoRoot, "asar", "v2", "dist", "src", "cli.js");
const catalogDir = join(repoRoot, "asar", "v2", "catalog");
// SHA256 of the v1-equivalent candidate on frozen old stock: v1 active set
// minus ui-controls-no-expand-on-hover (retired), with the
// wait-instead-of-block ui-build-run-busy-guard (see SPEC-AUDIT.md).
// Earlier pins: 7e5dd798… (pre-retirement), 853b95ab… (post-retirement).
// Pin history (each change was exactly the named selected-spec
// change): publish-route V||f||B label fix; editorgen-stable-ids
// bail-out warn; ui-save-compile-guard joining the selection;
// io-fab-cache-skip joining the selection; 2026-12-31 owner
// decision retiring the load/import io-* heap from the selection
// pending fresh editor-flow recon (see docs/EDITOR-FLOW-MAP.md);
// 2026-12-31 owner decision removing ui-saveproject-chunking (setTimeout
// yields per 50 files stretch saves badly while the window is unfocused)
// and deleting no-throttle (tried before, no measurable effect).
// Do NOT re-add io-prepare-persist: its persisted ve() memo
// caused intermittent mesh glitches cured only by clearing
// Temp/ProjectCache (suspected stale prepared results in
// prepared-memo.json).
const V1_OLD_CANDIDATE_SHA256 = "a77dac294c3e4b3d6dcd56a649fd83fd2102dc6cbde8d793b59dc3211e87d32c";

function sha256File(p: string): string {
  const { readFileSync } = require("node:fs") as typeof import("node:fs");
  return createHash("sha256").update(readFileSync(p)).digest("hex");
}

/**
 * Convert the current v2 busy-guard spec into an equivalent v1-format spec
 * against the frozen old stock (template expansion + variant pick), so the
 * v1 CLI can build the same candidate. Keeps the parity oracle honest after
 * intentional busy-guard behavior changes.
 */
function writeBusyGuardOracleSpec(v1SpecsDir: string): void {
  const spec = JSON.parse(
    readFileSync(join(catalogDir, "specs", "ui-build-run-busy-guard.spec.json"), "utf8"),
  ) as SpecV2;
  const index = openStock(oldStock);
  const files: Array<Record<string, unknown>> = [];
  for (const target of spec.targets) {
    const sel = target.selector;
    let leaf: string;
    let v1Path: string;
    if (sel.kind === "leafPrefix") {
      const matches = [...index.blobs.keys()]
        .filter((k) => k.startsWith(`js/${sel.value}.`) && k.endsWith(".js"))
        .sort();
      assert.equal(matches.length, 1, `leafPrefix ${sel.value} matches ${matches.length}`);
      leaf = matches[0]!;
      v1Path = leaf;
    } else {
      leaf = index.entryMap.get(sel.value)!;
      v1Path = `name:${sel.value}`;
    }
    const text = index.blobs.get(leaf)!.toString("utf8");
    const replacements: Array<Record<string, unknown>> = [];
    for (const patch of target.patches) {
      const count = patch.count ?? 1;
      if (patch.template) {
        const found = findAnchorsInText(text, leaf, {
          template: patch.template,
          scope: patch.scope,
        });
        assert.equal(found.length, 1, `${patch.id} template match`);
        const m = found[0]!;
        replacements.push({
          find: text.slice(m.offset, m.end),
          replace: renderTemplate(patch.replace ?? "", m.captures),
          count,
        });
        continue;
      }
      let chosen = patch;
      for (const variant of patch.variants ?? []) {
        if (variant.find && text.includes(variant.find)) {
          chosen = { ...patch, find: variant.find, replace: variant.replace };
          break;
        }
      }
      replacements.push({ find: chosen.find, replace: chosen.replace, count });
    }
    files.push({ path: v1Path, replacements });
  }
  writeFileSync(
    join(v1SpecsDir, "product", "ui", "ui-build-run-busy-guard.spec.json"),
    JSON.stringify({ id: spec.id, title: spec.title, risk: spec.risk, files }, null, 2) + "\n",
  );
}

test(
  "v2 build on frozen old stock is byte-identical to v1 active candidate",
  { skip: !existsSync(oldStock) },
  () => {
    const dir = mkdtempSync(join(tmpdir(), "v2par-"));
    const v2Out = join(dir, "v2-old.asar");
    execFileSync(
      process.execPath,
      [v2Cli, "build", "--stock", oldStock, "--catalog", catalogDir, "--out", v2Out, "--strict"],
      {
        stdio: "pipe",
      },
    );
    assert.equal(sha256File(v2Out), V1_OLD_CANDIDATE_SHA256);
    if (existsSync(v1Cli)) {
      // Build the v1 oracle with the retired spec removed from its selection.
      const v1Specs = join(dir, "v1-specs");
      cpSync(join(repoRoot, "asar", "v1", "specs"), v1Specs, { recursive: true });
      const activePath = join(v1Specs, "active.json");
      const active = JSON.parse(readFileSync(activePath, "utf8")) as { selected: string[] };
      active.selected = active.selected.filter((id) => id !== "ui-controls-no-expand-on-hover");
      writeFileSync(activePath, JSON.stringify(active));
      writeBusyGuardOracleSpec(v1Specs);
      const v1Out = join(dir, "v1-old.asar");
      execFileSync(
        process.execPath,
        [v1Cli, "build", "--stock", oldStock, "--specs", v1Specs, "--out", v1Out],
        { stdio: "pipe" },
      );
      assert.equal(sha256File(v1Out), sha256File(v2Out));
    }
  },
);
