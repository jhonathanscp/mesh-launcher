import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";

interface ModalProps {
  title: string;
  subtitle?: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
}

/** Overlay + painel padrão Mesh (superfície #181824, borda violeta hairline). */
export function Modal({ title, subtitle, onClose, children, footer, wide }: ModalProps) {
  const modal = (
    <div
      className="animate-modal-backdrop fixed inset-0 z-50 flex items-center justify-center bg-canvas/70 p-gutter-xl backdrop-blur-sm"
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        className={`animate-modal-panel flex max-h-[min(88vh,calc(100vh-2rem))] w-full flex-col overflow-hidden rounded-md border border-mesh-border bg-surface-variant shadow-2xl ${
          wide ? "max-w-3xl" : "max-w-lg"
        }`}
      >
        <header className="flex shrink-0 items-start justify-between gap-gutter-lg border-b border-mesh-border px-gutter-2xl py-gutter-lg">
          <div className="min-w-0">
            <h2 className="truncate text-headline-md font-bold text-on-surface">{title}</h2>
            {subtitle && <p className="mt-0.5 truncate text-body-sm text-on-surface-variant">{subtitle}</p>}
          </div>
          <button
            type="button"
            aria-label="Fechar"
            onClick={onClose}
            className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-control border border-mesh-border bg-surface text-on-surface-variant transition-colors hover:text-on-surface"
          >
            <X size={16} />
          </button>
        </header>

        <div className="min-h-0 flex-1 overflow-y-auto px-gutter-2xl py-gutter-lg">{children}</div>

        {footer && (
          <footer className="flex shrink-0 items-center justify-end gap-gutter-md border-t border-mesh-border px-gutter-2xl py-gutter-md">
            {footer}
          </footer>
        )}
      </div>
    </div>
  );

  if (typeof document === "undefined") {
    return modal;
  }
  return createPortal(modal, document.body);
}
