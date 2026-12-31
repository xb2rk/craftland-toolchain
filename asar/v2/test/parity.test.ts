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
// minus ui-controls-no-expand-on-hover (retired 2026-12-25), with the
// wait-instead-of-block ui-build-run-busy-guard (2026-12-25, see SPEC-AUDIT.md).
// Earlier pins: 7e5dd798… (pre-retirement), 853b95ab… (post-retirement).
// Re-pinned 2026-12-30 for the publish-route V||f||B label fix (194451d):
// the only selected-spec change since 1a1dc0a2…, so the candidate change is
// exactly that intentional label-expression change.
// Re-pinned again 2026-12-30 (Phase 11.4) for the editorgen-stable-ids
// bail-out warn (v1 oracle spec updated in the same commit): the candidate
// change is exactly the fcBail console.warn additions in that one spec.
// Re-pinned again 2026-12-30 (Phase 11.6) for ui-save-compile-guard joining
// the selection on both sides (v1 spec activated in active.json, v2 port
// added): the candidate change is exactly that one save-listener guard.
// Re-pinned again 2026-12-30 (Phase 12.1) for io-fab-cache-skip joining the
// selection on both sides (v2 promotion + v1 mirror spec): the candidate
// change is exactly that one fab-import gate.
// Re-pinned again 2026-12-30 (Phase 12.1) for io-prepare-persist joining the
// selection on both sides: the candidate change is exactly the ve() memo.
// Re-pinned back 2026-12-31 (Phase 12.1): io-prepare-persist reverted from
// the selection on both sides after intermittent mesh glitches cured only
// by clearing Temp/ProjectCache (suspected stale prepared results persisted
// in prepared-memo.json); pin returns to the fab-skip-era candidate.
const V1_OLD_CANDIDATE_SHA256 = "2e4d0a58fa0ced072d0e0db80af2eaa4cce6e43440df7cb7ba3db2e90feb3121";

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
