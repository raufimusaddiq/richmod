export const traceSuffix = (id) => {
  const value = String(id || "");
  return value.length > 6 ? value.slice(-6).toUpperCase() : "—";
};
