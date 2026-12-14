import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { existsSync, readFileSync, statSync } from "node:fs";
import { inflateSync, deflateSync } from "node:zlib";
import { splashDevices } from "../scripts/splash-devices.mjs";

const file = path => new URL(`../${path}`, import.meta.url);
const manifest = JSON.parse(readFileSync(file("public/manifest.webmanifest"), "utf8"));

function crc32(buffer) {
  let table = crc32.table;
  if (!table) {
    table = crc32.table = Array.from({ length: 256 }, (_, n) => {
      let c = n;
      for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
      return c >>> 0;
    });
  }
  let crc = 0xffffffff;
  for (const byte of buffer) crc = table[(crc ^ byte) & 0xff] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}

function chunk(type, data) {
  const length = Buffer.alloc(4);
  length.writeUInt32BE(data.length, 0);
  const body = Buffer.concat([Buffer.from(type, "ascii"), data]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(body), 0);
  return Buffer.concat([length, body, crc]);
}

function encodePng(width, height, channels, pixelAt) {
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8;
  ihdr[9] = channels === 4 ? 6 : 2;
  ihdr[10] = 0;
  ihdr[11] = 0;
  ihdr[12] = 0;
  const stride = width * channels;
  const raw = Buffer.alloc(height * (stride + 1));
  for (let y = 0; y < height; y++) {
    raw[y * (stride + 1)] = 0;
    for (let x = 0; x < stride; x++) raw[y * (stride + 1) + 1 + x] = pixelAt(x, y);
  }
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(raw)),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

function decodePng(buffer) {
  expect([...buffer.subarray(0, 8)]).toEqual([137, 80, 78, 71, 13, 10, 26, 10]);
  let offset = 8;
  let width = 0;
  let height = 0;
  let channels = 0;
  const chunks = [];
  while (offset < buffer.length) {
    const length = buffer.readUInt32BE(offset);
    const type = buffer.toString("ascii", offset + 4, offset + 8);
    const data = buffer.subarray(offset + 8, offset + 8 + length);
    if (type === "IHDR") {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      expect(data[8]).toBe(8);
      expect(data[9] === 2 || data[9] === 6).toBe(true);
      expect(data[12]).toBe(0);
      channels = data[9] === 6 ? 4 : 3;
    } else if (type === "IDAT") chunks.push(data);
    else if (type === "IEND") break;
    offset += 12 + length;
  }
  const raw = inflateSync(Buffer.concat(chunks));
  const stride = width * channels;
  const pixels = Buffer.alloc(height * stride);
  for (let y = 0; y < height; y += 1) {
    const filter = raw[y * (stride + 1)];
    const line = raw.subarray(y * (stride + 1) + 1, (y + 1) * (stride + 1));
    for (let x = 0; x < stride; x += 1) {
      const left = x >= channels ? pixels[y * stride + x - channels] : 0;
      const above = y > 0 ? pixels[(y - 1) * stride + x] : 0;
      const corner = y > 0 && x >= channels ? pixels[(y - 1) * stride + x - channels] : 0;
      let value = line[x];
      if (filter === 1) value += left;
      else if (filter === 2) value += above;
      else if (filter === 3) value += Math.floor((left + above) / 2);
      else if (filter === 4) {
        const estimate = left + above - corner;
        const distances = [Math.abs(estimate - left), Math.abs(estimate - above), Math.abs(estimate - corner)];
        value += distances[0] <= distances[1] && distances[0] <= distances[2] ? left : distances[1] <= distances[2] ? above : corner;
      }
      pixels[y * stride + x] = value & 0xff;
    }
  }
  return { width, height, channels, pixels };
}

const pixelGen = gen.tuple(
  gen.int({ min: 1, max: 8 }),
  gen.int({ min: 1, max: 8 }),
  gen.constantFrom(3, 4),
  gen.int({ min: 0, max: 255 }),
);

propTest("the PNG decoder round-trips generated images exactly", property(pixelGen, ([width, height, channels, seed]) => {
  const pixelAt = (x, y) => (x * 31 + y * 17 + seed) & 0xff;
  const png = decodePng(encodePng(width, height, channels, pixelAt));
  expect(png.width).toBe(width);
  expect(png.height).toBe(height);
  expect(png.channels).toBe(channels);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width * channels; x++) expect(png.pixels[y * width * channels + x]).toBe(pixelAt(x, y));
  }
}));

const MANIFEST_FACTS = {
  name: "Richmod — Keuangan keluarga",
  short_name: "Richmod",
  start_url: "/login",
  scope: "/",
  display: "standalone",
  background_color: "#000000",
  theme_color: "#000000",
  id: "/",
};

propTest("manifest is installable on iOS Safari and Android Chrome", property(gen.int({ min: 0, max: Object.keys(MANIFEST_FACTS).length - 1 }), (index) => {
  const field = Object.keys(MANIFEST_FACTS)[index];
  expect(manifest[field], field).toBe(MANIFEST_FACTS[field]);
})
  .example([0])
  .example([Object.keys(MANIFEST_FACTS).length - 1]));

function pngHeader(buffer) {
  expect([...buffer.subarray(0, 8)]).toEqual([137, 80, 78, 71, 13, 10, 26, 10]);
  let offset = 8;
  while (offset < buffer.length) {
    const length = buffer.readUInt32BE(offset);
    const type = buffer.toString("ascii", offset + 4, offset + 8);
    const data = buffer.subarray(offset + 8, offset + 8 + length);
    if (type === "IHDR") {
      expect(data[8]).toBe(8);
      expect(data[9] === 2 || data[9] === 6).toBe(true);
      expect(data[12]).toBe(0);
      return { width: data.readUInt32BE(0), height: data.readUInt32BE(4), channels: data[9] === 6 ? 4 : 3 };
    }
    if (type === "IEND") break;
    offset += 12 + length;
  }
  throw new Error("missing IHDR");
}

const REQUIRED_ICONS = [["192x192", "any"], ["512x512", "any"], ["512x512", "maskable"]];

const PNG_ASSETS = [
  ...REQUIRED_ICONS.map(([sizes, purpose]) => {
    const icon = manifest.icons.find(entry => entry.sizes === sizes && entry.purpose === purpose);
    const [width, height] = sizes.split("x").map(Number);
    return { path: icon ? `public${icon.src}` : "", width, height, channels: null, purpose, listed: icon };
  }),
  { path: "public/icons/apple-touch-icon-180.png", width: 180, height: 180, channels: 3, purpose: "apple-touch", listed: true },
];

propTest("every required manifest icon is a real PNG at its claimed size", property(gen.int({ min: 0, max: PNG_ASSETS.length - 1 }), (index) => {
  const asset = PNG_ASSETS[index];
  expect(asset.listed, asset.purpose).toBeTruthy();
  if (asset.channels == null) {
    expect(manifest.icons.find(entry => entry.sizes === `${asset.width}x${asset.height}` && entry.purpose === asset.purpose).type).toBe("image/png");
  }
  const path = file(asset.path);
  expect(statSync(path).isFile()).toBe(true);
  const header = pngHeader(readFileSync(path));
  expect([header.width, header.height]).toEqual([asset.width, asset.height]);
  if (asset.channels != null) expect(header.channels).toBe(asset.channels);
})
  .example([0])
  .example([PNG_ASSETS.length - 1]));

propTest("every required manifest icon fully decodes (inflate plus unfilter)", { maxRuns: 12 }, property(gen.int({ min: 0, max: PNG_ASSETS.length - 1 }), (index) => {
  const asset = PNG_ASSETS[index];
  const png = decodePng(readFileSync(file(asset.path)));
  expect([png.width, png.height]).toEqual([asset.width, asset.height]);
  expect(png.pixels.length).toBe(asset.width * asset.height * png.channels);
})
  .example([0]));

propTest("maskable icon keeps its mark inside the 80% safe circle", { maxRuns: 8 }, property(gen.int({ min: 0, max: 31 }), (offset) => {
  const png = decodePng(readFileSync(file("public/icons/maskable-512.png")));
  expect([png.width, png.height]).toEqual([512, 512]);
  const centre = png.width / 2;
  const radiusSq = (png.width * 0.4) ** 2;
  let mark = 0;
  let outside = null;
  for (let row = 0; row < png.height && !outside; row += 1) {
    const y = (row + offset) % png.height;
    for (let x = 0; x < png.width; x += 1) {
      const at = (y * png.width + x) * png.channels;
      if (png.pixels[at] > 180 && png.pixels[at + 2] < 180 && png.pixels[at + 1] > 120) {
        mark += 1;
        const dx = x + 0.5 - centre;
        const dy = y + 0.5 - centre;
        if (dx * dx + dy * dy > radiusSq) outside = `${x},${y}`;
      }
    }
  }
  expect(outside).toBeNull();
  expect(mark > png.width * png.height * 0.1).toBe(true);
  expect(png.pixels[0] < 100).toBe(true);
})
  .example([0]));

propTest("every iOS launch image is a real PNG of the size its media query claims", property(gen.int({ min: 0, max: splashDevices.length - 1 }), (index) => {
  const device = splashDevices[index];
  expect(splashDevices.length).toBe(12);
  const path = file(`public/splash/${device.file}`);
  expect(statSync(path).isFile()).toBe(true);
  const header = pngHeader(readFileSync(path));
  expect([header.width, header.height]).toEqual([device.pixelWidth, device.pixelHeight]);
  expect(header.channels).toBe(3);
  expect(device.media).toMatch(new RegExp(`\\(device-width: ${device.width}px\\) and \\(device-height: ${device.height}px\\) and \\(-webkit-device-pixel-ratio: ${device.ratio}\\)`));
  const sizes = new Set(splashDevices.map(item => `${item.pixelWidth}x${item.pixelHeight}`));
  expect(sizes.size).toBe(splashDevices.length);
})
  .example([0])
  .example([splashDevices.length - 1]));

propTest("every iOS launch image fully decodes (inflate plus unfilter)", { maxRuns: 12 }, property(gen.int({ min: 0, max: splashDevices.length - 1 }), (index) => {
  const device = splashDevices[index];
  expect(splashDevices.length).toBe(12);
  const png = decodePng(readFileSync(file(`public/splash/${device.file}`)));
  expect([png.width, png.height]).toEqual([device.pixelWidth, device.pixelHeight]);
  expect(png.channels).toBe(3);
  expect(png.pixels.length).toBe(device.pixelWidth * device.pixelHeight * 3);
})
  .example([0]));

const exportAssets = [
  { path: "public/sw.js", copy: "sw.js" },
  { path: "public/manifest.webmanifest", copy: "manifest.webmanifest" },
  ...manifest.icons.map(icon => ({ path: `public${icon.src}`, copy: icon.src.slice(1) })),
  ...splashDevices.map(device => ({ path: `public/splash/${device.file}`, copy: `splash/${device.file}` })),
];

propTest("the built export ships the worker and the manifest when present", property(gen.int({ min: 0, max: exportAssets.length - 1 }), (index) => {
  if (!existsSync(file("out/sw.js"))) return;
  const asset = exportAssets[index];
  expect(existsSync(file(`out/${asset.copy}`)), asset.copy).toBe(true);
  if (asset.copy === "sw.js" || asset.copy === "manifest.webmanifest") {
    expect(readFileSync(file(`out/${asset.copy}`), "utf8")).toBe(readFileSync(file(asset.path), "utf8"));
  }
})
  .example([0]));
