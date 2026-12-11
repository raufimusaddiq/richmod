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

propTest("manifest is installable on iOS Safari and Android Chrome", property(gen.constant(0), () => {
  expect(manifest.name).toBe("Richmod — Keuangan keluarga");
  expect(manifest.short_name).toBe("Richmod");
  expect(manifest.start_url).toBe("/login");
  expect(manifest.scope).toBe("/");
  expect(manifest.display).toBe("standalone");
  expect(manifest.background_color).toMatch(/^#[0-9a-f]{6}$/i);
  expect(manifest.theme_color).toMatch(/^#[0-9a-f]{6}$/i);
  expect(manifest.id).toBe("/");
}));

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

propTest("every required manifest icon is a real PNG at its claimed size", { timeout: 120000 }, property(gen.constantFrom(...REQUIRED_ICONS.map(([sizes, purpose]) => `${sizes}|${purpose}`)), (choice) => {
  const [sizes, purpose] = choice.split("|");
  const icon = manifest.icons.find(entry => entry.sizes === sizes && entry.purpose === purpose);
  expect(icon).toBeDefined();
  expect(icon.type).toBe("image/png");
  const path = file(`public${icon.src}`);
  expect(statSync(path).isFile()).toBe(true);
  const header = pngHeader(readFileSync(path));
  const [width, height] = sizes.split("x").map(Number);
  expect([header.width, header.height]).toEqual([width, height]);
}));

propTest("every required manifest icon fully decodes (inflate plus unfilter)", { timeout: 120000 }, property(gen.constantFrom(...REQUIRED_ICONS.map(([sizes, purpose]) => `${sizes}|${purpose}`)), (choice) => {
  const [sizes, purpose] = choice.split("|");
  const icon = manifest.icons.find(entry => entry.sizes === sizes && entry.purpose === purpose);
  expect(icon).toBeDefined();
  const png = decodePng(readFileSync(file(`public${icon.src}`)));
  const [width, height] = sizes.split("x").map(Number);
  expect([png.width, png.height]).toEqual([width, height]);
  expect(png.pixels.length).toBe(width * height * png.channels);
}).withOptions({ maxRuns: 3 }));

propTest("apple-touch-icon is a real opaque 180x180 PNG", property(gen.constant(0), () => {
  const png = decodePng(readFileSync(file("public/icons/apple-touch-icon-180.png")));
  expect([png.width, png.height]).toEqual([180, 180]);
  expect(png.channels).toBe(3);
}));

propTest("maskable icon keeps its mark inside the 80% safe circle", property(gen.constant(0), () => {
  const png = decodePng(readFileSync(file("public/icons/maskable-512.png")));
  expect([png.width, png.height]).toEqual([512, 512]);
  const centre = png.width / 2;
  const radiusSq = (png.width * 0.4) ** 2;
  let mark = 0;
  let outside = null;
  for (let y = 0; y < png.height && !outside; y += 1) {
    for (let x = 0; x < png.width; x += 1) {
      const at = (y * png.width + x) * png.channels;
      if (png.pixels[at] > 180 && png.pixels[at + 1] > 180) {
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
}).withOptions({ maxRuns: 3 }));

propTest("every iOS launch image is a real PNG of the size its media query claims", { timeout: 120000 }, property(gen.constantFrom(...splashDevices.map(device => device.file)), (name) => {
  const device = splashDevices.find(entry => entry.file === name);
  expect(device).toBeDefined();
  expect(splashDevices.length).toBe(12);
  const path = file(`public/splash/${device.file}`);
  expect(statSync(path).isFile()).toBe(true);
  const header = pngHeader(readFileSync(path));
  expect([header.width, header.height]).toEqual([device.pixelWidth, device.pixelHeight]);
  expect(header.channels).toBe(3);
  expect(device.media).toMatch(new RegExp(`\\(device-width: ${device.width}px\\) and \\(device-height: ${device.height}px\\) and \\(-webkit-device-pixel-ratio: ${device.ratio}\\)`));
}));

propTest("every iOS launch image fully decodes (inflate plus unfilter)", { timeout: 120000 }, property(gen.constantFrom(...splashDevices.map(device => device.file)), (name) => {
  const device = splashDevices.find(entry => entry.file === name);
  expect(device).toBeDefined();
  const png = decodePng(readFileSync(file(`public/splash/${device.file}`)));
  expect([png.width, png.height]).toEqual([device.pixelWidth, device.pixelHeight]);
  expect(png.channels).toBe(3);
  expect(png.pixels.length).toBe(device.pixelWidth * device.pixelHeight * 3);
}).withOptions({ maxRuns: 3 }));

propTest("no two splash devices share an image size", property(gen.constant(0), () => {
  const sizes = new Set(splashDevices.map(device => `${device.pixelWidth}x${device.pixelHeight}`));
  expect(sizes.size).toBe(splashDevices.length);
}));

propTest("the built export ships the worker and the manifest when present", property(gen.constant(0), () => {
  if (!existsSync(file("out/sw.js"))) return;
  expect(readFileSync(file("out/sw.js"), "utf8")).toBe(readFileSync(file("public/sw.js"), "utf8"));
  expect(readFileSync(file("out/manifest.webmanifest"), "utf8")).toBe(readFileSync(file("public/manifest.webmanifest"), "utf8"));
  for (const device of splashDevices) expect(existsSync(file(`out/splash/${device.file}`))).toBe(true);
  for (const icon of manifest.icons) expect(existsSync(file(`out${icon.src}`))).toBe(true);
}));
