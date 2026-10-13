// One place for every colour, space and text size in the app.
// Screens should never write a raw hex code or a random number.

export const colors = {
  bg: "#f8fafc",
  surface: "#ffffff",
  text: "#0f172a",
  muted: "#64748b",
  body: "#475569",
  brand: "#2563eb",
  dark: "#111827",
  border: "#e2e8f0",
  disabled: "#cbd5e1",
  success: "#16a34a",
  successBg: "#dcfce7",
  successText: "#15803d",
  danger: "#b91c1c",
  dangerBg: "#fee2e2",
  infoBg: "#dbeafe",
  infoText: "#1e40af",
  cameraBg: "#020617",
} as const;

export const space = {
  xs: 6,
  sm: 10,
  md: 16,
  lg: 24,
  xl: 32,
} as const;

export const radius = {
  sm: 10,
  md: 12,
  lg: 20,
  pill: 999,
} as const;

export const text = {
  title: { fontSize: 24, fontWeight: "700", color: colors.text },
  subtitle: { fontSize: 16, lineHeight: 24, color: colors.body },
  label: { fontSize: 14, color: colors.muted },
  value: { fontSize: 16, fontWeight: "600", color: colors.text },
  small: { fontSize: 14, lineHeight: 20, color: colors.muted },
} as const;
