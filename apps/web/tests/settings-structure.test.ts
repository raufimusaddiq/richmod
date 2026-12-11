import { expect } from "bun:test";
import { gen, property } from "@anomaly/tear/pbt";
import { propTest } from "@anomaly/tear/pbt/bun";
import { MEMBER_TAB_KEYS, SETTINGS_SECTIONS, SETTINGS_TABS, filterItems, tabFromLocation, tabsForRole } from "../app/lib/settingsTabs.js";

propTest("Keluarga has exactly the five deep-linkable tabs", property(gen.constant(0), () => {
  expect(SETTINGS_TABS.map(([key]) => key)).toEqual(["anggota", "akun", "kategori", "sumber", "notifikasi"]);
  expect(SETTINGS_TABS.map(([, label]) => label)).toEqual(["Anggota", "Akun & kekayaan", "Kategori & aturan", "Sumber otomatis", "Notifikasi"]);
}));

const sectionGen = gen.record({
  id: gen.oneOf(
    gen.constant("tambah-anggota"),
    gen.constant("rekening-manual"),
    gen.constant("akun-kekayaan"),
    gen.constant("wealth-accounts"),
    gen.constant("sumber-slip-gaji-utama"),
    gen.constant("tujuan-transfer-yang-dikenal"),
    gen.constant("kategori-keluarga"),
    gen.constant("aturan-kategori-otomatis"),
    gen.constant("notifikasi-bank"),
    gen.constant("provider-finansial"),
    gen.constant("email-telegram-dan-pemrosesan-otomatis"),
    gen.constant("status-pemrosesan"),
    gen.constant("tindakan"),
    gen.constant("email-masuk-terakhir"),
    gen.constant("notifikasi"),
    gen.constant("tidak-ada"),
  ),
});

const probeGen = gen.record({
  search: gen.oneOf(
    gen.constant(""),
    gen.constant("?tab=kategori"),
    gen.constant("?tab=anggota"),
    gen.constant("?tab=akun"),
    gen.constant("?tab=sumber"),
    gen.constant("?tab=notifikasi"),
    gen.constant("?tab=nope"),
  ),
  restricted: gen.bool(),
});

propTest("tabFromLocation resolves anchor first, then tab, restricted to allowed tabs", property(sectionGen, probeGen, ({ id }, { search, restricted }) => {
  const allowed = restricted ? tabsForRole(false).map(([key]) => key) : undefined;
  const result = allowed
    ? tabFromLocation(search, `#${id}`, allowed)
    : tabFromLocation(search, `#${id}`);
  const section = SETTINGS_SECTIONS.find(([sectionId]) => sectionId === id);
  const allowedKeys = restricted ? MEMBER_TAB_KEYS : SETTINGS_TABS.map(([key]) => key);
  if (section && allowedKeys.includes(section[1])) {
    expect(result).toEqual({ tab: section[1], anchor: id });
  } else {
    const requested = new URLSearchParams(search).get("tab");
    expect(result.tab).toBe(allowedKeys.includes(requested || "") ? requested : allowedKeys[0]);
    expect(result.anchor).toBe("");
  }
  expect(allowedKeys.includes(result.tab)).toBe(true);
})
  .example([{ id: "akun-kekayaan" }, { search: "", restricted: false }])
  .example([{ id: "status-pemrosesan" }, { search: "", restricted: false }])
  .example([{ id: "tindakan" }, { search: "", restricted: false }])
  .example([{ id: "tidak-ada" }, { search: "?tab=kategori", restricted: false }])
  .example([{ id: "tidak-ada" }, { search: "?tab=anggota", restricted: false }])
  .example([{ id: "tidak-ada" }, { search: "?tab=nope", restricted: false }])
  .example([{ id: "tidak-ada" }, { search: "", restricted: false }])
  .example([{ id: "kategori-keluarga" }, { search: "?tab=notifikasi", restricted: false }])
  .example([{ id: "notifikasi-bank" }, { search: "", restricted: true }])
  .example([{ id: "tidak-ada" }, { search: "?tab=sumber", restricted: true }])
  .example([{ id: "tidak-ada" }, { search: "?tab=notifikasi", restricted: true }]));

propTest("an existing anchor opens the tab that holds it", property(gen.constant(0), () => {
  expect(tabFromLocation("", "#akun-kekayaan")).toEqual({ tab: "akun", anchor: "akun-kekayaan" });
  expect(tabFromLocation("", "#status-pemrosesan")).toEqual({ tab: "sumber", anchor: "status-pemrosesan" });
  expect(tabFromLocation("", "#tindakan")).toEqual({ tab: "sumber", anchor: "tindakan" });
  expect(tabFromLocation("?tab=kategori", "")).toEqual({ tab: "kategori", anchor: "" });
  expect(tabFromLocation("?tab=anggota", "")).toEqual({ tab: "anggota", anchor: "" });
  expect(tabFromLocation("?tab=nope", "")).toEqual({ tab: "anggota", anchor: "" });
  expect(tabFromLocation("", "")).toEqual({ tab: "anggota", anchor: "" });
  expect(tabFromLocation("?tab=notifikasi", "#kategori-keluarga").tab).toBe("kategori");
  for (const id of ["rekening-manual", "akun-kekayaan", "wealth-accounts", "sumber-slip-gaji-utama", "tujuan-transfer-yang-dikenal", "notifikasi-bank", "provider-finansial", "kategori-keluarga", "aturan-kategori-otomatis", "email-telegram-dan-pemrosesan-otomatis", "status-pemrosesan", "notifikasi"]) {
    expect(SETTINGS_SECTIONS.some(([section]) => section === id)).toBe(true);
  }
}));

propTest("a member sees only Anggota and Notifikasi, and cannot deep-link past that", property(gen.constant(0), () => {
  expect(MEMBER_TAB_KEYS).toEqual(["anggota", "notifikasi"]);
  expect(tabsForRole(false).map(([key]) => key)).toEqual(["anggota", "notifikasi"]);
  expect(tabsForRole(true).length).toBe(5);
  expect(tabsForRole(true).map(([key]) => key)).toEqual(SETTINGS_TABS.map(([key]) => key));
  const allowed = tabsForRole(false).map(([key]) => key);
  expect(tabFromLocation("?tab=sumber", "", allowed)).toEqual({ tab: "anggota", anchor: "" });
  expect(tabFromLocation("", "#notifikasi-bank", allowed)).toEqual({ tab: "anggota", anchor: "" });
  expect(tabFromLocation("?tab=notifikasi", "", allowed)).toEqual({ tab: "notifikasi", anchor: "" });
}));

const itemGen = gen.record({
  name: gen.oneOf(gen.constant("Belanja rumah"), gen.constant("Transportasi"), gen.constant("Pasar Minggu"), gen.constant("Kantor"), gen.constant("")),
  normalizedName: gen.option(gen.constant("pasar minggu")),
  rawName: gen.option(gen.constant("PASAR MINGGU")),
});

propTest("filterItems keeps only substring matches across searchable fields", property(gen.array(itemGen, { maxLength: 5 }), gen.oneOf(gen.constant("rumah"), gen.constant("pasar"), gen.constant("tidak ada"), gen.constant("  "), gen.constant(""), gen.constant("BELANJA")), (items, query) => {
  const result = filterItems(items, query);
  const needle = String(query || "").trim().toLowerCase();
  if (!needle) {
    expect(result).toEqual(items);
  } else {
    for (const item of result) {
      const haystack = [item.name, item.displayName, item.normalizedName, item.rawName, item.bankName, item.providerName, item.employer, item.defaultCategoryName, item.institution].filter(Boolean).join(" ").toLowerCase();
      expect(haystack.includes(needle)).toBe(true);
    }
    expect(result.length).toBeLessThanOrEqual(items.length);
  }
})
  .example([[{ name: "Belanja rumah" }, { name: "Transportasi" }, { normalizedName: "Pasar Minggu", rawName: "PASAR MINGGU" }], "rumah"])
  .example([[{ name: "Belanja rumah" }, { name: "Transportasi" }, { normalizedName: "Pasar Minggu", rawName: "PASAR MINGGU" }], "pasar"])
  .example([[{ name: "Belanja rumah" }, { name: "Transportasi" }, { normalizedName: "Pasar Minggu", rawName: "PASAR MINGGU" }], "  "])
  .example([[{ name: "Belanja rumah" }, { name: "Transportasi" }, { normalizedName: "Pasar Minggu", rawName: "PASAR MINGGU" }], "tidak ada"]));

propTest("long lists filter with a result count and an empty state", property(gen.constant(0), () => {
  const items = [{ name: "Belanja rumah" }, { name: "Transportasi" }, { normalizedName: "Pasar Minggu", rawName: "PASAR MINGGU" }];
  expect(filterItems(items, "rumah").map(item => item.name)).toEqual(["Belanja rumah"]);
  expect(filterItems(items, "pasar").map(item => item.normalizedName)).toEqual(["Pasar Minggu"]);
  expect(filterItems(items, "  ").length).toBe(3);
  expect(filterItems(items, "tidak ada").length).toBe(0);
}));
