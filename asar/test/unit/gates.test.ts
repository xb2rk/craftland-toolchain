import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { findSha256 } from "../../src/specs/anchor";
import {
  dupscanUnallowed,
  extractStringLiterals,
  isWindowJS,
  loadDupAllowlist,
  printDuplicateGateReport,
  scanDuplicates,
  windowTexts,
} from "../../src/specs/dupscan";
import {
  DISPOSITION_ACCEPTED_MISS,
  DISPOSITION_LOADER,
  DISPOSITION_PATCHED,
  evaluateSignatures,
  extractWebpackModules,
  loadSignatureRegistry,
  parseSignatureRegistry,
  printSignatureReport,
  type SignatureDisposition,
  type SignatureRegistry,
} from "../../src/specs/signatures";
import type { Spec } from "../../src/specs/types";

const trickyChunk =
  '(()=>{var m={77677:(e,t,n)=>{const q=a/b/c;const s="} { 123:(e,t,n)=>{";const u=`tpl ${ {a:1} } tail }`;/* } */const re=/[}]/g;if(s){return "image merge: invalid canvas size"}},123:(e,t,n)=>{return "{77677}"}};})()';

function sigSpec(find: string): Spec {
  return {
    id: "s1",
    title: "s",
    risk: "low",
    files: [
      {
        path: "js/main.aaaa.js",
        replacements: [{ find, replace: "r", count: 1 }],
      },
    ],
  };
}

function sigRegistry(dispositions: SignatureDisposition[]): SignatureRegistry {
  return {
    signatures: [{ id: "dc", moduleIds: [77677], markers: ["image merge: invalid canvas size"] }],
    dispositions,
  };
}

test("extractWebpackModules masks strings/comments/templates/regex", () => {
  const chunk = Buffer.from(trickyChunk);
  const spans = extractWebpackModules("js/main.js", chunk);
  assert.equal(spans.length, 2);
  assert.deepEqual(
    spans.map((span) => span.moduleId),
    [77677, 123],
  );
  for (const span of spans) {
    assert.equal(span.unbalanced, false);
  }
  const seg = chunk.subarray(spans[0]!.start, spans[0]!.end).toString("utf8");
  assert.ok(seg.includes("image merge: invalid canvas size"));
  assert.ok(!seg.includes('return "{77677}"'));
});

test("extractWebpackModules flags unbalanced spans", () => {
  const spans = extractWebpackModules("js/x.js", Buffer.from('9:(e,t)=>{const s="unterminated'));
  assert.equal(spans.length, 1);
  assert.equal(spans[0]!.moduleId, 9);
  assert.equal(spans[0]!.unbalanced, true);
});

test("evaluateSignatures resolves dispositions and evidence", () => {
  const blobs = new Map([["js/main.aaaa.js", Buffer.from(trickyChunk)]]);
  const insideFind = 'return "image merge: invalid canvas size"';
  const chunks = new Map<string, string>();
  const patched: SignatureDisposition[] = [
    {
      signature: "dc",
      chunk: "js/main.aaaa.js",
      moduleId: 77677,
      disposition: DISPOSITION_PATCHED,
    },
  ];

  let rep = evaluateSignatures([sigSpec(insideFind)], blobs, chunks, sigRegistry(patched));
  assert.equal(rep.hits.length, 1);
  assert.equal(rep.missing.length, 0);
  assert.equal(rep.stale.length, 0);
  assert.deepEqual(rep.hits[0]?.patchedBy, ["s1#0"]);

  rep = evaluateSignatures([sigSpec(insideFind)], blobs, chunks, sigRegistry([]));
  assert.equal(rep.missing.length, 1);
  assert.match(rep.missing[0]!.missing, /no disposition/);

  rep = evaluateSignatures(
    [sigSpec("not in the chunk at all")],
    blobs,
    chunks,
    sigRegistry(patched),
  );
  assert.equal(rep.missing.length, 1);
  assert.match(rep.missing[0]!.missing, /no selected replacement find/);

  rep = evaluateSignatures(
    [sigSpec("nope")],
    blobs,
    chunks,
    sigRegistry([
      {
        signature: "dc",
        chunk: "js/main.aaaa.js",
        moduleId: 77677,
        disposition: DISPOSITION_ACCEPTED_MISS,
        reason: "documented miss",
      },
    ]),
  );
  assert.equal(rep.missing.length, 0);

  rep = evaluateSignatures(
    [sigSpec("nope")],
    blobs,
    chunks,
    sigRegistry([
      {
        signature: "dc",
        chunk: "js/main.aaaa.js",
        moduleId: 77677,
        disposition: DISPOSITION_LOADER,
        loaderModule: "console-filters",
      },
    ]),
  );
  assert.equal(rep.missing.length, 0);
  assert.equal(rep.hits[0]?.reason, "console-filters");

  const stale = [
    ...patched,
    {
      signature: "dc",
      chunk: "js/main.aaaa.js",
      moduleId: 999,
      disposition: DISPOSITION_ACCEPTED_MISS,
      reason: "never hits",
    },
  ];
  rep = evaluateSignatures([sigSpec(insideFind)], blobs, chunks, sigRegistry(stale));
  assert.equal(rep.stale.length, 1);
  assert.equal(rep.missing.length, 0);
});

test("evaluateSignatures finds marker-only hits and resolves chunk addresses", () => {
  const blobs = new Map([["js/main.aaaa.js", Buffer.from(trickyChunk)]]);
  const reg: SignatureRegistry = {
    signatures: [{ id: "dc2", markers: ["image merge: invalid canvas size"] }],
    dispositions: [],
  };
  const rep = evaluateSignatures([], blobs, null, reg);
  assert.equal(rep.hits.length, 1);
  assert.equal(rep.hits[0]?.moduleId, 77677);
  assert.equal(rep.missing.length, 1);
  assert.equal(rep.hits[0]?.chunkAddress, "name:main");
  const chunks = new Map([["4311", "js/main.aaaa.js"]]);
  const repChunk = evaluateSignatures([], blobs, chunks, reg);
  assert.equal(repChunk.hits[0]?.chunkAddress, "chunk:4311");
});

test("parseSignatureRegistry rejects invalid documents", () => {
  const valid =
    '{"signatures":[{"id":"dc","moduleIds":[77677],"markers":["m"]}],"dispositions":[{"signature":"dc","chunk":"chunk:4311","moduleId":77677,"disposition":"accepted-miss","reason":"ok"}]}';
  assert.ok(parseSignatureRegistry(valid));
  const bads = [
    '{"signatures":[{"id":"dc","moduleIds":[77677]}],"dispositions":[{"signature":"dc","chunk":"chunk:4311","moduleId":77677,"disposition":"accepted-miss"}]}',
    '{"signatures":[{"id":"dc","moduleIds":[77677]}],"dispositions":[{"signature":"dc","chunk":"chunk:4311","moduleId":77677,"disposition":"loader"}]}',
    '{"signatures":[{"id":"dc","moduleIds":[77677]}],"dispositions":[{"signature":"nope","chunk":"chunk:4311","moduleId":77677,"disposition":"patched"}]}',
    '{"signatures":[{"id":"dc","moduleIds":[77677]}],"dispositions":[{"signature":"dc","chunk":"chunk:4311","moduleId":77677,"disposition":"whatever"}]}',
    '{"signatures":[{"id":"dc","moduleIds":[1]},{"id":"dc","moduleIds":[2]}],"dispositions":[]}',
    '{"signatures":[{"id":"dc"}],"dispositions":[]}',
    '{"signatures":[{"id":"dc","moduleIds":[1],"bogus":true}],"dispositions":[]}',
    '{"signatures":[{"id":"dc","moduleIds":[1]}],"dispositions":[{"signature":"dc","chunk":"chunk:1","moduleId":1,"disposition":"patched","bogus":1}]}',
  ];
  for (const doc of bads) {
    assert.throws(() => parseSignatureRegistry(doc));
  }
});

test("loadSignatureRegistry returns null when file absent", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-sig-"));
  assert.equal(loadSignatureRegistry(dir), null);
  writeFileSync(
    join(dir, "signatures.json"),
    JSON.stringify({ signatures: [{ id: "dc", moduleIds: [1] }], dispositions: [] }),
  );
  assert.equal(loadSignatureRegistry(dir)?.signatures.length, 1);
});

test("printSignatureReport summarizes hits, missing and stale", () => {
  const lines: string[] = [];
  const n = printSignatureReport(
    {
      hits: [
        {
          signatureId: "dc",
          chunkLeaf: "js/a.js",
          chunkAddress: "name:a",
          moduleId: 1,
          start: 0,
          end: 10,
          unbalanced: false,
          disposition: "patched",
          reason: "",
          loaderModule: "",
          patchedBy: ["s1#0"],
          missing: "",
        },
      ],
      missing: [],
      stale: [
        {
          signature: "dc",
          chunk: "name:b",
          moduleId: 2,
          disposition: "accepted-miss",
          reason: "x",
        },
      ],
    },
    (line) => lines.push(line),
  );
  assert.equal(n, 1);
  assert.match(lines[0]!, /signature dispositions: 1 hit\(s\), 0 missing, 1 stale/);
  assert.match(lines[1]!, /\[dc\] name:a module 1 .* patched patched-by=s1#0/);
  assert.match(lines[2]!, /STALE disposition dc name:b module 2/);
});

test("extractStringLiterals preserves escapes, dedupes and splits templates", () => {
  const find =
    "fn('a long enough literal', \"another long literal\") + `template ${x} segment here`";
  assert.deepEqual(extractStringLiterals(find, 8), [
    "a long enough literal",
    "another long literal",
    "template ",
    " segment here",
  ]);
  const escaped = extractStringLiterals(
    "f('short', 'it\\'s a longer one', 'it\\'s a longer one')",
    8,
  );
  assert.equal(escaped.length, 1);
  assert.ok(escaped[0]!.startsWith("it\\'s"));
  assert.deepEqual(extractStringLiterals("no quotes at all here", 8), []);
});

test("isWindowJS excludes node_modules and non-js", () => {
  assert.equal(isWindowJS("js/a.js"), true);
  assert.equal(isWindowJS("node_modules/x/a.js"), false);
  assert.equal(isWindowJS("a.txt"), false);
});

function specWithFinds(id: string, files: Record<string, string[]>): Spec {
  return {
    id,
    title: id,
    risk: "low",
    files: Object.entries(files).map(([path, finds]) => ({
      path,
      replacements: finds.map((find) => ({ find, replace: "r", count: 1 })),
    })),
  };
}

function mapOf(obj: Record<string, string>): Map<string, string> {
  return new Map(Object.entries(obj));
}

test("scanDuplicates classifies uncovered, covered and unique finds", () => {
  const window = mapOf({
    "js/target.js": "code 'distinctive literal one' and 'second literal here'",
    "js/copy.js": "renamed 'distinctive literal one' and 'second literal here'",
    "js/lonely.js": "unrelated code",
  });
  const find = "x('distinctive literal one');y('second literal here')";
  const spec = specWithFinds("s1", { "js/target.js": [find] });

  let scan = scanDuplicates([spec], window, 8, 6);
  assert.equal(scan.results.length, 1);
  assert.equal(scan.results[0]?.disposition, "duplicate-found-unpatched");
  assert.equal(scan.results[0]?.candidates.length, 1);
  assert.equal(scan.results[0]?.candidates[0]?.chunk, "js/copy.js");

  const cover = specWithFinds("s2", {
    "js/copy.js": ["z('distinctive literal one');y('second literal here')"],
  });
  scan = scanDuplicates([spec, cover], window, 8, 6);
  assert.equal(scan.results[0]?.disposition, "patched-target");

  const window2 = mapOf({
    "js/target.js": window.get("js/target.js") as string,
    "js/lonely.js": "unrelated",
  });
  scan = scanDuplicates([spec], window2, 8, 6);
  assert.equal(scan.results[0]?.disposition, "unique");
});

test("scanDuplicates treats literals in >maxChunks as generic", () => {
  const window: Record<string, string> = {
    "js/target.js": "code 'common vocabulary token'",
  };
  for (let i = 0; i < 8; i++) {
    window[`js/other${String.fromCharCode(97 + i)}.js`] = "x 'common vocabulary token'";
  }
  const spec = specWithFinds("s1", {
    "js/target.js": ["f('common vocabulary token')"],
  });
  const scan = scanDuplicates([spec], mapOf(window), 8, 6);
  assert.equal(scan.results[0]?.disposition, "unique");
  assert.match(scan.results[0]?.reason ?? "", /generic/);
});

test("scanDuplicates detects exact-find copies and skips replace_file", () => {
  const find = "plainfindwithoutquotes";
  const window = mapOf({
    "js/a.js": "xx plainfindwithoutquotes yy",
    "js/b.js": "zz plainfindwithoutquotes ww",
  });
  const spec = specWithFinds("s1", { "js/a.js": [find] });
  let scan = scanDuplicates([spec], window, 8, 6);
  assert.equal(scan.results[0]?.disposition, "duplicate-found-unpatched");
  assert.equal(scan.results[0]?.candidates[0]?.exact, true);
  assert.match(scan.results[0]?.candidates[0]?.evidence ?? "", /offset=\d+ context=/);

  const rfSpec: Spec = {
    id: "rf",
    title: "rf",
    risk: "low",
    files: [{ path: "js/a.js", replace_file: { source: "s", sha256: "h" } }],
  };
  scan = scanDuplicates([rfSpec], mapOf({ "js/a.js": "x" }), 8, 6);
  assert.equal(scan.results.length, 0);
  assert.equal(scan.replaceFileRecords.length, 1);
  assert.equal(scan.replaceFileRecords[0]?.specId, "rf");
});

test("scanDuplicates uses resolved paths for coverage", () => {
  const window = mapOf({
    "js/gd.js": 'x("distinctive literal one")',
    "js/copy.js": 'y("distinctive literal one")',
  });
  const a = specWithFinds("sa", { "chunk:4311": ['x("distinctive literal one")'] });
  const cover = specWithFinds("sb", { "name:copy": ['z("distinctive literal one")'] });
  const resolve = (path: string): string => {
    if (path === "chunk:4311") return "js/gd.js";
    if (path === "name:copy") return "js/copy.js";
    return path;
  };
  let scan = scanDuplicates([a, cover], window, 8, 6, resolve);
  for (const result of scan.results) {
    assert.equal(result.disposition, "patched-target");
  }
  assert.equal(scan.results[0]?.path, "chunk:4311");
  assert.equal(scan.results[0]?.resolvedPath, "js/gd.js");

  scan = scanDuplicates([a, cover], window, 8, 6);
  for (const result of scan.results) {
    assert.equal(result.disposition, "duplicate-found-unpatched");
  }
});

test("dupscanUnallowed matches alternate chunk spellings and pins find hash", () => {
  const find = 'x("distinctive literal one")';
  const results = [
    {
      specId: "s1",
      path: "chunk:4311",
      resolvedPath: "js/gd.js",
      index: 0,
      find,
      expectedCount: 1,
      rawLiterals: [],
      distinctiveLiterals: [],
      genericLiterals: [],
      targetLiteralCounts: new Map<string, number>(),
      disposition: "duplicate-found-unpatched",
      reason: "",
      candidates: [
        {
          chunk: "js/copy.js",
          matchedLiterals: [],
          exact: false,
          coveredBy: ["s2#0"],
          evidence: "",
        },
        {
          chunk: "js/other.111.js",
          matchedLiterals: [],
          exact: false,
          coveredBy: [],
          evidence: "",
        },
        { chunk: "js/third.js", matchedLiterals: [], exact: false, coveredBy: [], evidence: "" },
      ],
    },
  ];
  const chunks = new Map([["9", "js/other.111.js"]]);
  const allow = [
    {
      specId: "s1",
      path: "chunk:4311",
      findSha256: findSha256(find),
      candidateChunk: "name:other",
      reason: "documented candidate",
    },
  ];
  let bad = dupscanUnallowed(results, allow, chunks);
  assert.equal(bad.length, 1);
  assert.equal(bad[0]?.candidateLeaf, "js/third.js");
  assert.equal(bad[0]?.candidateAddress, "name:third");

  results[0]!.find = 'x("distinctive literal one edited")';
  bad = dupscanUnallowed(results, allow, chunks);
  assert.equal(bad.length, 2);
});

test("loadDupAllowlist validates schema and duplicate keys", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-dup-"));
  assert.equal(loadDupAllowlist(dir), null);
  const sha = findSha256("findtext");
  const write = (content: unknown): void => {
    writeFileSync(join(dir, "dupscan-allowlist.json"), JSON.stringify(content));
  };
  write({
    entries: [
      {
        specId: "s1",
        path: "chunk:4311",
        findSha256: sha,
        candidateChunk: "chunk:1370",
        reason: "ok",
      },
    ],
  });
  assert.equal(loadDupAllowlist(dir)?.length, 1);
  write({
    entries: [{ specId: "s1", path: "chunk:4311", findSha256: sha, candidateChunk: "chunk:1370" }],
  });
  assert.throws(() => loadDupAllowlist(dir), /missing reason/);
  write({
    entries: [
      {
        specId: "s1",
        path: "chunk:4311",
        findSha256: sha,
        candidateChunk: "chunk:1370",
        reason: "ok",
      },
      {
        specId: "s1",
        path: "chunk:4311",
        findSha256: sha,
        candidateChunk: "chunk:1370",
        reason: "dup",
      },
    ],
  });
  assert.throws(() => loadDupAllowlist(dir), /duplicate allowlist entry/);
  write({ entries: [], bogus: true });
  assert.throws(() => loadDupAllowlist(dir), /unknown field/);
});

test("printDuplicateGateReport counts uncovered and unallowlisted", () => {
  const lines: string[] = [];
  const results = [
    {
      specId: "s1",
      path: "chunk:4311",
      resolvedPath: "js/gd.js",
      index: 0,
      find: 'x("distinctive literal one")',
      expectedCount: 1,
      rawLiterals: [],
      distinctiveLiterals: [],
      genericLiterals: [],
      targetLiteralCounts: new Map<string, number>(),
      disposition: "duplicate-found-unpatched",
      reason: "",
      candidates: [
        { chunk: "js/copy.js", matchedLiterals: [], exact: true, coveredBy: [], evidence: "" },
      ],
    },
  ];
  const n = printDuplicateGateReport((line) => lines.push(line), results, [], new Map());
  assert.equal(n, 1);
  assert.match(
    lines[0]!,
    /dupscan gate: 1 replacement\(s\) duplicate-found-unpatched, 1 uncovered candidate\(s\), 0 allowlisted, 1 unallowlisted/,
  );
  assert.match(lines[1]!, /DUP-UNALLOWED \[s1\] chunk:4311#0 candidate=name:copy/);
});

test("windowTexts and pathResolver shape blobs for scans", () => {
  const { scanDuplicates: _unused } = { scanDuplicates };
  void _unused;
  const blobs = new Map<string, Buffer>([
    ["js/a.js", Buffer.from("x")],
    ["node_modules/m/index.js", Buffer.from("y")],
  ]);
  assert.deepEqual([...windowTexts(blobs).keys()], ["js/a.js"]);
});
