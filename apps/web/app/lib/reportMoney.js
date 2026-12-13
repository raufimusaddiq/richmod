const units = [
  { limit: 1000000000000n, label: "triliun" },
  { limit: 1000000000n, label: "miliar" },
  { limit: 1000000n, label: "juta" },
];

const grouped = value => value.toString().replace(/\B(?=(\d{3})+(?!\d))/g, ".");

export function reportUnit(suffix) {
  return units.find(unit => suffix === ` ${unit.label}`)?.limit;
}

export function reportMoney(value) {
  if (value == null || value === "") return "—";
  const text = String(value).trim();
  const negative = text.startsWith("-");
  if (!/^[+-]?\d+(?:\.0+)?$/.test(text)) return "—";
  const digits = text.replace(/^[+-]/, "").split(".")[0];
  const amount = BigInt(digits);
  const sign = negative && amount !== 0n ? "−" : "";
  const unit = units.find(({ limit }) => amount >= limit && amount * 100n % limit === 0n);
  if (!unit) return `${sign}Rp${grouped(amount)}`;
  const scaled = amount * 100n / unit.limit;
  const whole = grouped(scaled / 100n);
  const cents = (scaled % 100n).toString().padStart(2, "0").replace(/0+$/, "");
  return `${sign}Rp${whole}${cents ? `,${cents}` : ""} ${unit.label}`;
}
