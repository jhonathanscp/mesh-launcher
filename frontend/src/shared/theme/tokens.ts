/**
 * Espelho tipado dos tokens do Mesh Design System (docs/design/mesh_design_system.md)
 * para consumo em TypeScript. A fonte visual é src/index.css (@theme, Tailwind v4).
 */
export const meshColors = {
  canvas: "#09090F",
  surface: "#11111A",
  surfaceVariant: "#181824",
  surfaceElevated: "#202030",
  primary: "#5B21B6",
  primaryHover: "#6D28D9",
  primaryGlow: "#7C3AED",
  secondary: "#8B5CF6",
  secondarySoft: "#A78BFA",
  outline: "#27223B",
  outlineSubtle: "#1E1B2E",
  meshBorder: "rgba(139, 92, 246, 0.16)",
  onBackground: "#F4F4F6",
  onSurfaceVariant: "#9CA3AF",
  textMuted: "#6B7280",
  success: "#10B981",
  warning: "#F59E0B",
  error: "#EF4444",
} as const;

export const meshFonts = {
  sans: '"Plus Jakarta Sans", ui-sans-system, system-ui, sans-serif',
  mono: '"JetBrains Mono", ui-monospace, "Cascadia Mono", monospace',
} as const;

export const meshRadius = {
  sm: "6px",
  control: "8px",
  md: "12px",
  lg: "16px",
  full: "9999px",
} as const;
