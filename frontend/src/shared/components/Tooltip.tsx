import { useEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

interface TooltipProps {
  content: ReactNode;
  children: ReactNode;
  label?: string;
}

/**
 * Tooltip portal acessível por hover ou foco, posicionado acima/abaixo do
 * gatilho sem sofrer recorte de containers com overflow.
 */
export function Tooltip({ content, children, label }: TooltipProps) {
  const triggerRef = useRef<HTMLSpanElement>(null);
  const [open, setOpen] = useState(false);
  const [coords, setCoords] = useState<{ top: number; left: number; placeBelow: boolean }>({
    top: 0,
    left: 0,
    placeBelow: false,
  });

  useEffect(() => {
    if (!open || !triggerRef.current) return;
    const update = () => {
      const rect = triggerRef.current?.getBoundingClientRect();
      if (!rect) return;
      const placeBelow = rect.top < 140;
      const left = Math.min(Math.max(rect.left + rect.width / 2, 160), window.innerWidth - 160);
      setCoords({
        top: placeBelow ? rect.bottom + 8 : rect.top - 8,
        left,
        placeBelow,
      });
    };
    update();
    window.addEventListener("scroll", update, true);
    window.addEventListener("resize", update);
    return () => {
      window.removeEventListener("scroll", update, true);
      window.removeEventListener("resize", update);
    };
  }, [open]);

  return (
    <span
      ref={triggerRef}
      tabIndex={0}
      aria-label={label}
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
      onFocus={() => setOpen(true)}
      onBlur={() => setOpen(false)}
      className="inline-flex cursor-help items-center outline-none"
    >
      {children}
      {open &&
        typeof document !== "undefined" &&
        createPortal(
          <div
            role="tooltip"
            style={{ top: coords.top, left: coords.left }}
            className={`pointer-events-none fixed z-[70] w-72 -translate-x-1/2 rounded-md border border-secondary/35 bg-surface-variant px-3 py-2.5 text-body-sm text-on-surface shadow-2xl ${
              coords.placeBelow ? "" : "-translate-y-full"
            }`}
          >
            {content}
          </div>,
          document.body,
        )}
    </span>
  );
}
