import { reportUnit } from "./reportMoney.js";

export const CHART_DRAW_MS = 700;
export const COUNT_UP_MS = 800;
export const CHART_EASING = "ease-out";
export const REDUCED_MOTION_QUERY = "(prefers-reduced-motion: reduce)";

function mediaQuery() {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return null;
  return window.matchMedia(REDUCED_MOTION_QUERY);
}

export function prefersReducedMotion() {
  const query = mediaQuery();
  return query ? query.matches : true;
}

export function subscribeReducedMotion(callback) {
  const query = mediaQuery();
  if (!query) return () => {};
  if (typeof query.addEventListener === "function") {
    query.addEventListener("change", callback);
    return () => query.removeEventListener("change", callback);
  }
  query.addListener?.(callback);
  return () => query.removeListener?.(callback);
}

export function easeOutCubic(progress) {
  const clamped = Math.min(1, Math.max(0, progress));
  return 1 - Math.pow(1 - clamped, 3);
}

export function chartMotionProps(active, onAnimationEnd) {
  const props = { isAnimationActive: active, animationBegin: 0, animationDuration: CHART_DRAW_MS, animationEasing: CHART_EASING };
  if (onAnimationEnd) props.onAnimationEnd = onAnimationEnd;
  return props;
}

export function datasetKey(data) {
  try { return JSON.stringify(data ?? null); } catch { return String(Date.now()); }
}

const grouped = new Intl.NumberFormat("id-ID", { maximumFractionDigits: 0 });
const compact = new Intl.NumberFormat("id-ID", { maximumFractionDigits: 2 });
const NUMBER_TOKEN = /\d+(?:\.\d{3})*/;

const LEADING_SIGN = /^[−+-]/;

export function parseCountUpText(text) {
  const source = String(text ?? "");
  const match = NUMBER_TOKEN.exec(source);
  if (!match) return null;
  const digits = match[0].replace(/\./g, "");
  const tail = source.slice(match.index + match[0].length);
  const fraction = /^,(\d{1,2})(?= )/.exec(tail);
  const unit = source.slice(0, match.index).endsWith("Rp") && reportUnit(tail.slice(fraction?.[0].length ?? 0));
  const magnitude = unit
    ? Number(BigInt(digits + (fraction?.[1] ?? "").padEnd(2, "0")) * unit / 100n)
    : Number(digits);
  if (!Number.isSafeInteger(magnitude)) return null;
  const lead = LEADING_SIGN.exec(source.slice(0, match.index))?.[0] ?? "";
  const negative = lead === "−" || lead === "-";
  return {
    prefix: source.slice(lead.length, match.index),
    positiveSign: lead === "+" ? "+" : "",
    suffix: unit && fraction ? tail.slice(fraction[0].length) : tail,
    scale: unit ? Number(unit) : 1,
    value: negative ? -magnitude : magnitude,
  };
}

export function countUpText(parsed, value) {
  if (parsed.scale > 1) {
    const scaled = Math.round(value / (parsed.scale / 100)) / 100;
    const sign = scaled < 0 ? "−" : scaled > 0 ? parsed.positiveSign : "";
    return `${sign}${parsed.prefix}${compact.format(Math.abs(scaled))}${parsed.suffix}`;
  }
  const rounded = Math.round(value);
  const sign = rounded < 0 ? "−" : rounded > 0 ? parsed.positiveSign : "";
  return `${sign}${parsed.prefix}${grouped.format(Math.abs(rounded))}${parsed.suffix}`;
}

export function countUpValue(from, to, progress) {
  if (progress >= 1) return to;
  return from + (to - from) * easeOutCubic(progress);
}

export function startCountUp({ from, to, duration = COUNT_UP_MS, onFrame, onDone, now = () => performance.now(), schedule = callback => requestAnimationFrame(callback), cancel = handle => cancelAnimationFrame(handle) }) {
  let handle = null;
  let stopped = false;
  const begin = now();
  const tick = () => {
    if (stopped) return;
    const progress = duration > 0 ? (now() - begin) / duration : 1;
    if (progress >= 1) {
      onFrame(to);
      onDone();
      return;
    }
    onFrame(countUpValue(from, to, progress));
    handle = schedule(tick);
  };
  handle = schedule(tick);
  return () => {
    stopped = true;
    if (handle != null) cancel(handle);
  };
}
