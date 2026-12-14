export function jakartaDateTimeLocal(date = new Date()) {
  const parts = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Jakarta", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(date);
  const value = Object.fromEntries(parts.map(part => [part.type, part.value]));
  return `${value.year}-${value.month}-${value.day}T${value.hour}:${value.minute}`;
}

export function jakartaLocalToRFC3339(value) {
  return `${value}:00+07:00`;
}

export function wealthSnapshotPayload(accounts, observation, form) {
  const items = accounts.filter(item => item.active !== false).map(item => {
    const result = { wealthAccountId: item.id, valueIdr: form.get(`value-${item.id}`), source: "MANUAL", note: form.get(`note-${item.id}`) || null };
    if (observation?.resolvedWealthAccountId === item.id) result.source = "DOCUMENT";
    return result;
  });
  return { observedAt: jakartaLocalToRFC3339(form.get("observedAt")), observationId: observation?.id || null, items };
}
