import { buildSite } from "../../scripts/build.mjs";

const outDir = process.argv[2];
if (!outDir) throw new Error("usage: web3-build-site-child <outDir>");
const site = await buildSite({ mode: "production", outDir, quiet: true });
process.stdout.write(JSON.stringify(site));
