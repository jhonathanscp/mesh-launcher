import { useEffect, useRef, useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from "react";
import { Check, ChevronDown } from "lucide-react";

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

export interface DropdownOption {
  value: string;
  label: string;
}

interface DropdownSelectProps {
  value: string;
  onChange: (value: string) => void;
  options: DropdownOption[];
  ariaLabel: string;
  className?: string;
}

/**
 * Seletor customizado no tema Mesh (substitui o <select> nativo do SO, cujo
 * popup foge do tema). Painel escuro com entrada suave, fecha no clique fora
 * e no Esc, check no item selecionado.
 */
export function DropdownSelect({ value, onChange, options, ariaLabel, className = "" }: DropdownSelectProps) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const selected = options.find((option) => option.value === value) ?? options[0];

  useEffect(() => {
    if (!open) return undefined;
    const onPointerDown = (event: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onPointerDown);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("mousedown", onPointerDown);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  return (
    <div ref={rootRef} className={`relative shrink-0 ${className}`}>
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={ariaLabel}
        onClick={() => setOpen((prev) => !prev)}
        className={`flex items-center justify-between gap-gutter-sm whitespace-nowrap rounded-control border bg-surface-variant px-gutter-md py-2 text-label-lg font-semibold transition-colors ${
          open
            ? "border-secondary text-on-surface"
            : "border-mesh-border text-on-surface-variant hover:text-on-surface"
        }`}
      >
        <span>{selected?.label ?? ""}</span>
        <ChevronDown
          size={16}
          className={`shrink-0 transition-transform duration-150 ${open ? "rotate-180" : ""}`}
          aria-hidden="true"
        />
      </button>
      {open && (
        <div
          role="listbox"
          aria-label={ariaLabel}
          className="animate-dropdown-enter absolute top-full left-0 z-50 mt-1.5 flex max-h-72 w-max min-w-full max-w-sm flex-col gap-0.5 overflow-y-auto rounded-md border border-mesh-border bg-surface p-1 shadow-2xl"
        >
          {options.map((option) => {
            const isSelected = option.value === value;
            return (
              <button
                key={option.value || "__empty"}
                type="button"
                role="option"
                aria-selected={isSelected}
                onClick={() => {
                  onChange(option.value);
                  setOpen(false);
                }}
                className={`flex items-center justify-between gap-gutter-lg whitespace-nowrap rounded-sm px-gutter-md py-2 text-left text-body-md transition-colors ${
                  isSelected
                    ? "bg-primary/25 font-semibold text-secondary-soft"
                    : "text-on-surface-variant hover:bg-primary/15 hover:text-on-surface"
                }`}
              >
                <span>{option.label}</span>
                {isSelected && <Check size={15} className="shrink-0" aria-hidden="true" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function FieldLabel({ children }: { children: ReactNode }) {
  return <span className="mb-1.5 block text-label-sm font-semibold text-on-surface-variant">{children}</span>;
}
