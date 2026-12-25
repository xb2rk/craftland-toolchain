import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

import type { CatalogV2 } from "../../src/types";

/** Write a catalog in the on-disk split layout (index + dispositions + per-spec files). */
export function writeSplitCatalog(dir: string, catalog: CatalogV2): void {
  mkdirSync(join(dir, "specs"), { recursive: true });
  writeFileSync(
    join(dir, "catalog.json"),
    `${JSON.stringify(
      {
        schemaVersion: 2,
        baselineId: catalog.baselineId,
        selection: catalog.selection,
        denyList: catalog.denyList,
      },
      null,
      2,
    )}\n`,
  );
  writeFileSync(
    join(dir, "dispositions.json"),
    `${JSON.stringify({ dispositions: catalog.dispositions ?? [] }, null, 2)}\n`,
  );
  for (const spec of catalog.specs) {
    writeFileSync(join(dir, "specs", `${spec.id}.spec.json`), `${JSON.stringify(spec, null, 2)}\n`);
  }
}
