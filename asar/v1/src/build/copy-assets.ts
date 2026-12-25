import { copyRuntimeAssets } from "./assets";

const dest = copyRuntimeAssets();
process.stdout.write(`runtime assets: ${dest}\n`);
