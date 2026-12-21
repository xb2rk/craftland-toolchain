import assert from "node:assert/strict";
import { execFile, fork } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { monitorEventLoopDelay, performance } from "node:perf_hooks";
import { promisify } from "node:util";
import { gzipSync } from "node:zlib";

const exec = promisify(execFile);
const platformNames = ["Android", "IOS", "WebGL"] as const;
type Platform = (typeof platformNames)[number];
const platformDir = (platform: Platform): string => (platform === "IOS" ? "Ios" : platform);
const yieldLoop = (): Promise<void> => new Promise((resolve) => setImmediate(resolve));

export interface TextureGroup {
  id: string;
  files: string[];
  bytes: number;
}

export interface AtlasFile {
  file: string;
  bytes: number;
}

export interface TextureFixture {
  root: string;
  groups: TextureGroup[];
  code: string;
  buffers?: Map<string, Buffer>;
}

export interface AtlasFixture {
  atlas: AtlasFile[];
  pvr: string;
  scratch: string;
}

export interface TextureStats {
  platforms: number;
  pvrMs: number;
  readMs: number;
  failures: number;
  asyncReads?: number;
  readProfile?: { errors: number };
  [key: string]: unknown;
}

export interface AtlasStats {
  hash: number;
  pvr: number;
  pvrProcessSum: number;
  packProxy: number;
  saveProxy: number;
}

export interface Job {
  project: string;
  root: string;
  mode: "files" | "ram" | "serial" | "pool3";
  execution: "solo" | "overlap";
  round: number;
  type: "texture" | "atlas";
  limit: number;
  extracted: string;
  pvr: string;
  scratch: string;
}

export interface JobResult {
  project: string;
  mode: string;
  type: "texture" | "atlas";
  execution: string;
  round: number;
  start: number;
  wallMs: number;
  cpuMs: number;
  loopP99Ms: number;
  loopMaxMs: number;
  utilization: number;
  count: number;
  stats: TextureStats | AtlasStats;
  hash: string;
}

export function rendererMethods(extracted: string): string {
  const dir = path.join(extracted, "js");
  const name = fs.readdirSync(dir).find((file) => /^common~\.[^.]+\.js$/.test(file));
  assert(name, "Pass the extracted directory of a verified trial ASAR");
  const bundle = fs.readFileSync(path.join(dir, name as string), "utf8");
  function section(from: string, to: string): string {
    const start = bundle.indexOf(from);
    assert.notEqual(start, -1, from);
    const end = bundle.indexOf(to, start);
    assert(end > start, to);
    return bundle.slice(start, end);
  }
  const code =
    section("async pacTexture(e,t,fc,probe)", "async pacAudio(") +
    section("loadPacItemInternal(e,t,i,a,fcBytes)", "Prepare(e,t,i,a)");
  assert(code.includes("FCC_TEXTURE_READ_PROFILE"), "Texture profiler is absent");
  return code;
}

export function textureFiles(root: string, limit: number): TextureGroup[] {
  const cache = path.join(root, "Cache");
  const groups: TextureGroup[] = [];
  for (const entry of fs.readdirSync(cache, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;
    const files = platformNames.map((platform) =>
      path.join(cache, entry.name, platformDir(platform), entry.name + ".pvr"),
    );
    const sizes = files.map((file) => fs.statSync(file, { throwIfNoEntry: false })?.size ?? 0);
    if (sizes.every(Boolean)) {
      groups.push({ id: entry.name, files, bytes: sizes.reduce((sum, n) => sum + n, 0) });
    }
  }
  groups.sort((a, b) => a.bytes - b.bytes || a.id.localeCompare(b.id));
  const count = Math.min(groups.length, limit);
  assert(count > 0, "No complete PVR groups in " + cache);
  return Array.from(
    { length: count },
    (_, index) => groups[Math.floor((index * groups.length) / count)] as TextureGroup,
  );
}

export function textureHost(
  code: string,
  root: string,
  files: Map<string, Buffer>,
  fromMemory: boolean,
): any {
  const deps: Record<string, unknown> = {
    Ke: { CurrentProjectFolder: root, GetFullPath: (source: string) => source },
    He: { JoinPath: path.join, ExistsSync: fs.existsSync, ReadFileSync: fs.readFileSync },
    T: { ot: async () => true },
    r: { i: { EUGCResourceType: { Texture2D: 3 }, UGCResourcePackageItem: class {} } },
    process: { env: { FCC_TEXTURE_READ_PROFILE: "1" } },
    require: () => ({
      promises: fromMemory
        ? {
            async open(file: string) {
              await yieldLoop();
              const payload = files.get(path.normalize(file));
              assert(payload, file);
              return {
                async readFile() {
                  await yieldLoop();
                  return payload;
                },
                async close() {
                  await yieldLoop();
                },
              };
            },
          }
        : fs.promises,
    }),
  };
  const Host = new Function(...Object.keys(deps), "return class {" + code + "}")(
    ...Object.values(deps),
  ) as any;
  const host = new Host();
  Object.assign(host, {
    __fcPreviewResource: true,
    addCustomRsource() {},
    readableTexture: new Set(),
  });
  return host;
}

export function atlasFiles(root: string, limit: number): AtlasFile[] {
  const dir = path.join(root, "Cache", "Atlas");
  const rows = fs
    .readdirSync(dir, { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => {
      const file = path.join(dir, entry.name, "merged_image.png");
      return { file, bytes: fs.statSync(file, { throwIfNoEntry: false })?.size ?? 0 };
    })
    .filter(({ bytes }) => bytes > 0)
    .sort((a, b) => b.bytes - a.bytes || a.file.localeCompare(b.file));
  assert(rows.length, "No merged atlas PNGs");
  return rows.slice(0, limit);
}

export async function textureTrial(
  fixture: TextureFixture,
  mode: "files" | "ram",
): Promise<{ stats: TextureStats; blobs: Buffer[] }> {
  const stats: TextureStats = { platforms: 0, pvrMs: 0, readMs: 0, failures: 0 };
  const host = textureHost(
    fixture.code,
    fixture.root,
    fixture.buffers ?? new Map(),
    mode === "ram",
  );
  const blobs: any[] = [];
  let yieldAt = performance.now() + 16;
  for (const group of fixture.groups) {
    const texture = { fileId: group.id, nsResourceId: group.id, path: group.id + ".png" };
    blobs.push(
      ...(await Promise.all(
        platformNames.map((platform) => host.pacTexture(texture, platform, stats)),
      )),
    );
    if (performance.now() >= yieldAt) {
      await yieldLoop();
      yieldAt = performance.now() + 16;
    }
  }
  assert.equal(stats.asyncReads, fixture.groups.length * platformNames.length);
  assert.equal(stats.readProfile?.errors, 0);
  return { stats, blobs: blobs.map((item: any) => item.Data) };
}

const atlasFlags: Record<Platform, string[]> = {
  Android: ["-flip", "y", "-f", "ETC2_RGBA,UBN", "-q", "etcfast"],
  IOS: ["-flip", "y", "-f", "ASTC_6x6,UBN,sRGB"],
  WebGL: ["-flip", "y", "-f", "BC3,UBN,sRGB"],
};

export async function atlasTrial(
  fixture: AtlasFixture,
  parallelism: number,
): Promise<{ stats: AtlasStats; blobs: Buffer[] }> {
  const target = fs.mkdtempSync(path.join(fixture.scratch, "atlas-"));
  const stats: AtlasStats = { hash: 0, pvr: 0, pvrProcessSum: 0, packProxy: 0, saveProxy: 0 };
  const jobs: Array<{ p: Platform; file: string; out: string }> = [];
  for (const [index, { file }] of fixture.atlas.entries()) {
    const start = performance.now();
    createHash("sha256").update(fs.readFileSync(file)).digest();
    stats.hash += performance.now() - start;
    for (const platform of platformNames) {
      jobs.push({ p: platform, file, out: path.join(target, index + "-" + platform + ".pvr") });
    }
  }
  const start = performance.now();
  let next = 0;
  async function convert(): Promise<void> {
    while (next < jobs.length) {
      const job = jobs[next++] as { p: Platform; file: string; out: string };
      const tool = path.join(
        fixture.pvr,
        job.p === "Android" ? "PVRTexToolCLI_etc2.exe" : "PVRTexToolCLI.exe",
      );
      const begin = performance.now();
      const result = await exec(tool, ["-i", job.file, "-o", job.out, ...atlasFlags[job.p]], {
        windowsHide: true,
        cwd: fixture.pvr,
      });
      assert(
        !/Error:/i.test(result.stdout + result.stderr) && fs.existsSync(job.out),
        "PVR conversion failed",
      );
      stats.pvrProcessSum += performance.now() - begin;
    }
  }
  await Promise.all(Array.from({ length: parallelism }, convert));
  stats.pvr = performance.now() - start;
  const blobs: Buffer[] = [];
  for (const job of jobs) {
    let t = performance.now();
    const bytes = fs.readFileSync(job.out);
    const zipped = gzipSync(bytes);
    const payload = zipped.length + 8 < bytes.length ? zipped : bytes;
    stats.packProxy += performance.now() - t;
    t = performance.now();
    fs.writeFileSync(job.out + ".payload", payload);
    stats.saveProxy += performance.now() - t;
    blobs.push(bytes);
  }
  return { stats, blobs };
}

export async function worker(job: Job): Promise<void> {
  const fixture =
    job.type === "texture"
      ? {
          root: job.root,
          groups: textureFiles(job.root, job.limit),
          code: rendererMethods(job.extracted),
        }
      : {
          atlas: atlasFiles(job.root, job.limit),
          pvr: job.pvr,
          scratch: job.scratch,
        };
  if (job.type === "texture") {
    (fixture as TextureFixture).buffers = new Map(
      (fixture as TextureFixture).groups.flatMap(({ files }) =>
        files.map((file) => [path.normalize(file), fs.readFileSync(file)] as [string, Buffer]),
      ),
    );
  }
  process.send?.({ ready: true });
  process.once("message", async ({ time }: { time: number }) => {
    try {
      await new Promise((resolve) => setTimeout(resolve, Math.max(0, time - Date.now())));
      const idle = monitorEventLoopDelay({ resolution: 1 });
      idle.enable();
      await new Promise((resolve) => setTimeout(resolve, 3));
      const start = performance.now();
      const beganAt = Date.now();
      const cpuStart = process.cpuUsage();
      const eluStart = performance.eventLoopUtilization();
      const { stats, blobs } =
        job.type === "texture"
          ? await textureTrial(fixture as TextureFixture, job.mode as "files" | "ram")
          : await atlasTrial(fixture as AtlasFixture, job.mode === "serial" ? 1 : 3);
      const wallMs = performance.now() - start;
      const cpu = process.cpuUsage(cpuStart);
      const eventLoop = performance.eventLoopUtilization(eluStart);
      await new Promise((resolve) => setTimeout(resolve, 3));
      idle.disable();
      const hash = createHash("sha256");
      for (const bytes of blobs) hash.update(bytes);
      process.send?.({
        project: job.project,
        mode: job.mode,
        type: job.type,
        execution: job.execution,
        round: job.round,
        start: beganAt,
        wallMs,
        cpuMs: (cpu.user + cpu.system) / 1000,
        loopP99Ms: idle.percentile(99) / 1e6,
        loopMaxMs: idle.max / 1e6,
        utilization: eventLoop.utilization,
        count: blobs.length,
        stats,
        hash: hash.digest("hex"),
      } satisfies JobResult);
      process.disconnect?.();
    } catch (error) {
      console.error(error);
      process.exit(1);
    }
  });
}

export async function execute(jobs: Job[]): Promise<JobResult[]> {
  const ready: Array<Promise<void>> = [];
  const results: Array<Promise<JobResult>> = [];
  const children = jobs.map((job) => {
    const child = fork(__filename, ["--child", JSON.stringify(job)], {
      stdio: ["ignore", "inherit", "inherit", "ipc"],
      windowsHide: true,
    });
    let readyDone!: () => void;
    let readyFail!: (error: Error) => void;
    ready.push(
      new Promise<void>((resolve, reject) => ((readyDone = resolve), (readyFail = reject))),
    );
    results.push(
      new Promise<JobResult>((resolve, reject) => {
        child.on("message", (message: any) => (message.ready ? readyDone() : resolve(message)));
        child.once("error", (error) => {
          readyFail(error);
          reject(error);
        });
        child.once("exit", (code) => {
          if (code !== 0) {
            const error = new Error(job.project + " worker exited " + code);
            readyFail(error);
            reject(error);
          }
        });
      }),
    );
    return child;
  });
  const finished = Promise.all(results);
  finished.catch(() => {});
  try {
    await Promise.all(ready);
    const time = Date.now() + 100;
    for (const child of children) child.send({ time });
    return await finished;
  } catch (error) {
    for (const child of children) if (child.exitCode === null) child.kill();
    throw error;
  }
}

export interface BenchmarkConfig {
  projects: Record<string, string>;
  scratch: string;
  extracted: string;
  pvr: string;
  type?: "texture" | "atlas";
  textureGroups?: number;
  textureRounds?: number;
  atlasPages?: number;
  atlasRounds?: number;
}

export async function main(): Promise<void> {
  if (process.argv[2] === "--child") {
    return worker(JSON.parse(process.argv[3] as string) as Job);
  }
  const config = JSON.parse(
    fs.readFileSync(process.argv[2] as string, "utf8").replace(/^\uFEFF/, ""),
  ) as BenchmarkConfig;
  const specs = [
    {
      type: "texture" as const,
      modes: ["files", "ram"] as Array<"files" | "ram">,
      limit: config.textureGroups ?? 96,
      rounds: config.textureRounds ?? 3,
    },
    {
      type: "atlas" as const,
      modes: ["serial", "pool3"] as Array<"serial" | "pool3">,
      limit: config.atlasPages ?? 2,
      rounds: config.atlasRounds ?? 2,
    },
  ];
  fs.mkdirSync(config.scratch, { recursive: true });
  const hashes = new Map<string, string>();
  for (const spec of specs) {
    if (config.type && config.type !== spec.type) continue;
    for (let round = 0; round < spec.rounds; round++) {
      const modes = round % 2 ? [...spec.modes].reverse() : spec.modes;
      const executions: Array<"overlap" | "solo"> =
        round % 2 ? ["overlap", "solo"] : ["solo", "overlap"];
      for (const execution of executions) {
        for (const mode of modes) {
          const jobs: Job[] = Object.entries(config.projects).map(([project, root]) => ({
            project,
            root,
            mode,
            execution,
            round,
            type: spec.type,
            limit: spec.limit,
            extracted: config.extracted,
            pvr: config.pvr,
            scratch: config.scratch,
          }));
          const outputs = execution === "overlap" ? await execute(jobs) : [];
          if (execution === "solo") for (const job of jobs) outputs.push(...(await execute([job])));
          for (const row of outputs) {
            const key = row.project + ":" + spec.type;
            const previous = hashes.get(key);
            if (previous !== undefined) {
              assert.equal(row.hash, previous, key + " output differs");
            }
            hashes.set(key, row.hash);
            console.log(JSON.stringify(row));
          }
        }
      }
    }
  }
}

if (require.main === module) {
  main().catch((error) => {
    console.error(error);
    process.exitCode = 1;
  });
}
