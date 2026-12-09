import type { ButtonHTMLAttributes, InputHTMLAttributes, ReactNode } from "react";

/** Botão primário roxo (#5B21B6 → hover #6D28D9). */
export function PrimaryButton({
  className = "",
  children,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button
      type="button"
      className={`inline-flex items-center justify-center gap-gutter-sm rounded-control border border-primary-glow/50 bg-primary px-gutter-lg py-2.5 text-label-lg font-semibold text-on-primary transition-colors hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-50 ${className}`}
      {...props}
    >
      {children}
    </button>
  );
}

/** Botão secundário sobre superfície elevada. */
export function SecondaryButton({
  className = "",
  children,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button
      type="button"
      className={`inline-flex items-center justify-center gap-gutter-sm rounded-control border border-mesh-border bg-surface-variant px-gutter-lg py-2.5 text-label-lg font-semibold text-on-surface-variant transition-colors hover:bg-surface-elevated hover:text-on-surface disabled:cursor-not-allowed disabled:opacity-50 ${className}`}
      {...props}
    >
      {children}
    </button>
  );
}

/** Botão destrutivo discreto (hover avermelhado). */
export function DangerButton({
  className = "",
  children,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button
      type="button"
      className={`inline-flex items-center justify-center gap-gutter-sm rounded-control border border-mesh-border bg-surface-variant px-gutter-md py-2 text-label-lg font-semibold text-on-surface-variant transition-colors hover:border-error/50 hover:bg-error/15 hover:text-error disabled:cursor-not-allowed disabled:opacity-50 ${className}`}
      {...props}
    >
      {children}
    </button>
  );
}

interface TextFieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string;
  mono?: boolean;
}

export function TextField({ label, mono, id, className = "", ...props }: TextFieldProps) {
  const inputId = id ?? `field-${label.toLowerCase().replace(/\s+/g, "-")}`;
  return (
    <label htmlFor={inputId} className="block">
      <span className="mb-1.5 block text-label-sm font-semibold text-on-surface-variant">{label}</span>
      <input
        id={inputId}
        className={`w-full rounded-control border border-mesh-border bg-surface px-gutter-md py-2 text-body-md text-on-surface outline-none transition-colors placeholder:text-text-muted focus:border-secondary focus:ring-1 focus:ring-secondary ${mono ? "font-mono text-mono-md tabular-nums" : ""} ${className}`}
        {...props}
      />
    </label>
  );
}

interface SwitchProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  disabled?: boolean;
}

/** Toggle padrão Mesh (trilho 40px, knob circular). */
export function Switch({ checked, onChange, label, disabled }: SwitchProps) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative h-6 w-11 shrink-0 rounded-full border transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
        checked ? "border-primary-glow/60 bg-primary" : "border-mesh-border bg-surface"
      }`}
    >
      <span
        className={`absolute top-1/2 h-4.5 w-4.5 -translate-y-1/2 rounded-full bg-on-surface transition-all ${
          checked ? "left-[24px]" : "left-[3px]"
        }`}
      />
    </button>
  );
}

export function FieldLabel({ children }: { children: ReactNode }) {
  return <span className="mb-1.5 block text-label-sm font-semibold text-on-surface-variant">{children}</span>;
}
