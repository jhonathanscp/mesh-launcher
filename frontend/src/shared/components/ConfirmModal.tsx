import { useEffect } from "react";
import { Modal } from "./Modal";
import { DangerButton, PrimaryButton, SecondaryButton } from "./controls";

interface ConfirmModalProps {
  title: string;
  description: string;
  confirmLabel?: string;
  cancelLabel?: string;
  /** Variante destrutiva (vermelha) para exclusões/remoções. */
  destructive?: boolean;
  busy?: boolean;
  onConfirm: () => void;
  onClose: () => void;
}

/**
 * Diálogo de confirmação no tema Mesh — substitui qualquer
 * alert/confirm/prompt nativo do navegador/WebView2.
 * Fecha com Esc ou clique fora (via Modal) e NÃO trava o scroll do
 * body ao fechar (nenhum overflow é aplicado à página).
 */
export function ConfirmModal({
  title,
  description,
  confirmLabel = "Confirmar",
  cancelLabel = "Cancelar",
  destructive = false,
  busy = false,
  onConfirm,
  onClose,
}: ConfirmModalProps) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !busy) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [busy, onClose]);

  return (
    <Modal
      title={title}
      onClose={busy ? () => undefined : onClose}
      footer={
        <>
          <SecondaryButton disabled={busy} onClick={onClose}>
            {cancelLabel}
          </SecondaryButton>
          {destructive ? (
            <DangerButton disabled={busy} onClick={onConfirm}>
              {busy ? "Processando…" : confirmLabel}
            </DangerButton>
          ) : (
            <PrimaryButton disabled={busy} onClick={onConfirm}>
              {busy ? "Processando…" : confirmLabel}
            </PrimaryButton>
          )}
        </>
      }
    >
      <p className="text-body-md text-on-surface-variant">{description}</p>
    </Modal>
  );
}
