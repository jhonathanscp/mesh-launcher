import { useEffect } from "react";
import { createPortal } from "react-dom";
import { ChevronLeft, ChevronRight, X } from "lucide-react";

interface ScreenshotLightboxProps {
  screenshots: string[];
  index: number;
  title: string;
  onIndexChange: (nextIndex: number) => void;
  onClose: () => void;
}

/**
 * Modal em portal para visualização em tamanho real das capturas de tela
 * do jogo, com navegação por setas, teclado (←/→/Esc) e contador.
 */
export function ScreenshotLightbox({
  screenshots,
  index,
  title,
  onIndexChange,
  onClose,
}: ScreenshotLightboxProps) {
  const total = screenshots.length;
  const safeIndex = ((index % total) + total) % total;
  const currentSrc = screenshots[safeIndex];

  useEffect(() => {
    const handleKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        onClose();
      } else if (event.key === "ArrowLeft" && total > 1) {
        event.preventDefault();
        onIndexChange((safeIndex - 1 + total) % total);
      } else if (event.key === "ArrowRight" && total > 1) {
        event.preventDefault();
        onIndexChange((safeIndex + 1) % total);
      }
    };
    window.addEventListener("keydown", handleKey);
    return () => window.removeEventListener("keydown", handleKey);
  }, [onClose, onIndexChange, safeIndex, total]);

  if (!currentSrc) return null;

  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label={`Captura ${safeIndex + 1} de ${total} — ${title}`}
      className="fixed inset-0 z-[60] flex items-center justify-center bg-black/85 p-gutter-xl backdrop-blur-sm"
      onClick={onClose}
    >
      <button
        type="button"
        onClick={(event) => {
          event.stopPropagation();
          onClose();
        }}
        aria-label="Fechar galeria"
        title="Fechar (Esc)"
        className="absolute top-4 right-4 z-10 inline-flex h-10 w-10 items-center justify-center rounded-full border border-white/15 bg-surface/95 text-on-surface shadow-lg transition-colors hover:border-white/30 hover:bg-surface-elevated"
      >
        <X size={20} />
      </button>

      {total > 1 && (
        <button
          type="button"
          onClick={(event) => {
            event.stopPropagation();
            onIndexChange((safeIndex - 1 + total) % total);
          }}
          aria-label="Captura anterior"
          className="mr-gutter-md inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-white/15 bg-surface/90 text-on-surface transition-colors hover:border-white/30 hover:bg-surface-elevated"
        >
          <ChevronLeft size={22} />
        </button>
      )}

      <div className="flex max-h-[88vh] max-w-[85vw] flex-col items-center gap-gutter-md">
        <img
          src={currentSrc}
          alt={`${title} — captura ${safeIndex + 1}`}
          onClick={(event) => event.stopPropagation()}
          className="max-h-[80vh] max-w-full rounded-md border border-mesh-border object-contain shadow-2xl"
        />
        <span
          onClick={(event) => event.stopPropagation()}
          className="rounded-full border border-mesh-border bg-surface/90 px-3 py-1 font-mono text-mono-sm text-on-surface-variant tabular-nums"
        >
          {safeIndex + 1} / {total}
        </span>
      </div>

      {total > 1 && (
        <button
          type="button"
          onClick={(event) => {
            event.stopPropagation();
            onIndexChange((safeIndex + 1) % total);
          }}
          aria-label="Próxima captura"
          className="ml-gutter-md inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-white/15 bg-surface/90 text-on-surface transition-colors hover:border-white/30 hover:bg-surface-elevated"
        >
          <ChevronRight size={22} />
        </button>
      )}
    </div>,
    document.body,
  );
}
