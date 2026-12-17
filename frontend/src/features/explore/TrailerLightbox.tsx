import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  Loader2,
  Maximize,
  Minimize,
  Pause,
  Play,
  Volume1,
  Volume2,
  VolumeX,
  X,
} from "lucide-react";

interface TrailerLightboxProps {
  src: string;
  poster?: string;
  title: string;
  onClose: () => void;
}

function formatMediaTime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return "0:00";
  const total = Math.floor(seconds);
  const mins = Math.floor(total / 60);
  const secs = total % 60;
  return `${mins}:${secs.toString().padStart(2, "0")}`;
}

/**
 * Modal em portal com player customizado (estilo escuro moderno do Mesh)
 * para reprodução do trailer principal sem os controles nativos do navegador.
 */
export function TrailerLightbox({
  src,
  poster,
  title,
  onClose,
}: TrailerLightboxProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const progressRef = useRef<HTMLDivElement>(null);
  const hideTimerRef = useRef<number | null>(null);
  const scrubbingRef = useRef(false);

  const [playing, setPlaying] = useState(true);
  const [buffering, setBuffering] = useState(true);
  const [error, setError] = useState(false);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [bufferedEnd, setBufferedEnd] = useState(0);
  const [volume, setVolume] = useState(0.85);
  const [muted, setMuted] = useState(false);
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [controlsVisible, setControlsVisible] = useState(true);
  const [controlsHovered, setControlsHovered] = useState(false);

  const clearHideTimer = useCallback(() => {
    if (hideTimerRef.current !== null) {
      window.clearTimeout(hideTimerRef.current);
      hideTimerRef.current = null;
    }
  }, []);

  const scheduleHideControls = useCallback(() => {
    clearHideTimer();
    if (!playing || controlsHovered || error) return;
    hideTimerRef.current = window.setTimeout(() => {
      setControlsVisible(false);
    }, 2500);
  }, [clearHideTimer, controlsHovered, error, playing]);

  const revealControls = useCallback(() => {
    setControlsVisible(true);
    scheduleHideControls();
  }, [scheduleHideControls]);

  useEffect(() => {
    if (!playing || controlsHovered || error) {
      clearHideTimer();
      setControlsVisible(true);
    } else {
      scheduleHideControls();
    }
    return clearHideTimer;
  }, [clearHideTimer, controlsHovered, error, playing, scheduleHideControls]);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    video.volume = volume;
    video.muted = muted;
  }, [muted, volume]);

  // Libera os buffers de mídia do WebView2 ao fechar o modal.
  useEffect(() => {
    const video = videoRef.current;
    return () => {
      clearHideTimer();
      if (!video) return;
      video.pause();
      video.removeAttribute("src");
      video.load();
    };
  }, [clearHideTimer]);

  useEffect(() => {
    const onFullscreenChange = () => {
      setIsFullscreen(document.fullscreenElement === containerRef.current);
    };
    document.addEventListener("fullscreenchange", onFullscreenChange);
    return () => document.removeEventListener("fullscreenchange", onFullscreenChange);
  }, []);

  const togglePlay = useCallback(() => {
    const video = videoRef.current;
    if (!video || error) return;
    if (video.paused || video.ended) {
      void video.play().catch(() => {
        setPlaying(false);
      });
    } else {
      video.pause();
    }
    revealControls();
  }, [error, revealControls]);

  const toggleMute = useCallback(() => {
    setMuted((prev) => {
      const next = !prev;
      if (!next && volume === 0) {
        setVolume(0.75);
      }
      return next;
    });
    revealControls();
  }, [revealControls, volume]);

  const toggleFullscreen = useCallback(() => {
    const el = containerRef.current;
    if (!el) return;
    if (document.fullscreenElement === el) {
      void document.exitFullscreen().catch(() => undefined);
    } else {
      void el.requestFullscreen?.().catch(() => undefined);
    }
    revealControls();
  }, [revealControls]);

  const seekBy = useCallback(
    (deltaSeconds: number) => {
      const video = videoRef.current;
      if (!video || !Number.isFinite(video.duration) || video.duration <= 0) return;
      const next = Math.min(video.duration, Math.max(0, video.currentTime + deltaSeconds));
      video.currentTime = next;
      setCurrentTime(next);
      revealControls();
    },
    [revealControls],
  );

  useEffect(() => {
    const handleKey = (event: KeyboardEvent) => {
      const isInput = event.target instanceof HTMLInputElement;
      if (event.key === "Escape") {
        if (document.fullscreenElement === containerRef.current) return;
        event.preventDefault();
        onClose();
      } else if (event.key === " " || event.key.toLowerCase() === "k") {
        event.preventDefault();
        togglePlay();
      } else if (event.key.toLowerCase() === "m") {
        event.preventDefault();
        toggleMute();
      } else if (event.key.toLowerCase() === "f") {
        event.preventDefault();
        toggleFullscreen();
      } else if (!isInput && event.key === "ArrowLeft") {
        event.preventDefault();
        seekBy(-5);
      } else if (!isInput && event.key === "ArrowRight") {
        event.preventDefault();
        seekBy(5);
      }
    };
    window.addEventListener("keydown", handleKey);
    return () => window.removeEventListener("keydown", handleKey);
  }, [onClose, seekBy, toggleFullscreen, toggleMute, togglePlay]);

  const updateSeekFromPointer = (clientX: number) => {
    const track = progressRef.current;
    const video = videoRef.current;
    if (!track || !video || !duration) return;
    const rect = track.getBoundingClientRect();
    if (rect.width <= 0) return;
    const ratio = Math.min(1, Math.max(0, (clientX - rect.left) / rect.width));
    const targetTime = ratio * duration;
    video.currentTime = targetTime;
    setCurrentTime(targetTime);
  };

  const progressPct = duration > 0 ? Math.min(100, (currentTime / duration) * 100) : 0;
  const bufferedPct = duration > 0 ? Math.min(100, (bufferedEnd / duration) * 100) : 0;
  const showOverlayControls = controlsVisible || !playing || buffering || error;

  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label={`Trailer principal — ${title}`}
      className="fixed inset-0 z-[60] flex items-center justify-center bg-black/85 p-gutter-xl backdrop-blur-sm"
      onClick={onClose}
    >
      <button
        type="button"
        onClick={(event) => {
          event.stopPropagation();
          onClose();
        }}
        aria-label="Fechar trailer"
        title="Fechar (Esc)"
        className="absolute top-4 right-4 z-10 inline-flex h-10 w-10 items-center justify-center rounded-full border border-white/15 bg-surface/95 text-on-surface shadow-lg transition-colors hover:border-white/30 hover:bg-surface-elevated"
      >
        <X size={20} />
      </button>

      <div
        ref={containerRef}
        onClick={(event) => event.stopPropagation()}
        onMouseMove={revealControls}
        onMouseLeave={() => {
          if (playing && !controlsHovered && !scrubbingRef.current) {
            setControlsVisible(false);
          }
        }}
        className="relative aspect-video w-full max-w-5xl overflow-hidden rounded-md border border-mesh-border bg-black shadow-2xl select-none"
      >
        {error ? (
          <div className="flex h-full w-full flex-col items-center justify-center gap-gutter-md p-gutter-xl text-center">
            <p className="max-w-md text-body-md text-on-surface-variant">
              Não foi possível reproduzir este formato de trailer no player embutido.
            </p>
            <button
              type="button"
              onClick={onClose}
              className="rounded-sm border border-mesh-border bg-surface px-4 py-2 text-body-sm font-medium text-on-surface transition-colors hover:bg-surface-elevated"
            >
              Fechar
            </button>
          </div>
        ) : (
          <>
            <video
              ref={videoRef}
              key={src}
              src={src}
              poster={poster}
              autoPlay
              playsInline
              preload="metadata"
              onClick={togglePlay}
              onDoubleClick={toggleFullscreen}
              onPlay={() => {
                setPlaying(true);
                setError(false);
              }}
              onPause={() => setPlaying(false)}
              onEnded={() => setPlaying(false)}
              onWaiting={() => setBuffering(true)}
              onCanPlay={() => setBuffering(false)}
              onPlaying={() => setBuffering(false)}
              onLoadedMetadata={(event) => {
                const vid = event.currentTarget;
                setDuration(Number.isFinite(vid.duration) ? vid.duration : 0);
              }}
              onTimeUpdate={(event) => {
                if (scrubbingRef.current) return;
                const vid = event.currentTarget;
                setCurrentTime(vid.currentTime);
                if (vid.buffered.length > 0) {
                  setBufferedEnd(vid.buffered.end(vid.buffered.length - 1));
                }
              }}
              onProgress={(event) => {
                const vid = event.currentTarget;
                if (vid.buffered.length > 0) {
                  setBufferedEnd(vid.buffered.end(vid.buffered.length - 1));
                }
              }}
              onError={() => {
                setError(true);
                setBuffering(false);
                setPlaying(false);
              }}
              className="h-full w-full cursor-pointer bg-black object-contain"
            />

            {buffering && (
              <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/25">
                <span className="inline-flex h-12 w-12 items-center justify-center rounded-full border border-white/15 bg-black/60 text-white backdrop-blur-sm">
                  <Loader2 size={22} className="animate-spin" />
                </span>
              </div>
            )}

            {!playing && !buffering && (
              <button
                type="button"
                onClick={togglePlay}
                aria-label="Reproduzir trailer"
                className="group absolute inset-0 flex items-center justify-center bg-black/20 transition-colors hover:bg-black/10 focus:outline-none"
              >
                <span className="inline-flex h-16 w-16 items-center justify-center rounded-full border border-primary-glow/60 bg-primary/90 text-on-primary shadow-xl transition-transform group-hover:scale-105">
                  <Play size={28} className="translate-x-0.5" fill="currentColor" />
                </span>
              </button>
            )}

            <div
              onMouseEnter={() => setControlsHovered(true)}
              onMouseLeave={() => setControlsHovered(false)}
              className={`absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/90 via-black/55 to-transparent px-4 pt-10 pb-3 transition-opacity duration-200 ${
                showOverlayControls ? "opacity-100" : "pointer-events-none opacity-0"
              }`}
            >
              <div
                ref={progressRef}
                role="slider"
                tabIndex={0}
                aria-label="Progresso do trailer"
                aria-valuemin={0}
                aria-valuemax={Math.floor(duration)}
                aria-valuenow={Math.floor(currentTime)}
                onPointerDown={(event) => {
                  event.stopPropagation();
                  scrubbingRef.current = true;
                  event.currentTarget.setPointerCapture(event.pointerId);
                  updateSeekFromPointer(event.clientX);
                }}
                onPointerMove={(event) => {
                  if (!scrubbingRef.current) return;
                  updateSeekFromPointer(event.clientX);
                }}
                onPointerUp={(event) => {
                  if (!scrubbingRef.current) return;
                  scrubbingRef.current = false;
                  event.currentTarget.releasePointerCapture(event.pointerId);
                  revealControls();
                }}
                className="group/bar relative mb-2.5 flex h-4 cursor-pointer items-center"
              >
                <div className="relative h-1 w-full overflow-hidden rounded-full bg-white/20 transition-all group-hover/bar:h-1.5">
                  <div
                    className="absolute inset-y-0 left-0 bg-white/30"
                    style={{ width: `${bufferedPct}%` }}
                  />
                  <div
                    className="absolute inset-y-0 left-0 bg-primary"
                    style={{ width: `${progressPct}%` }}
                  />
                </div>
                <span
                  className="pointer-events-none absolute top-1/2 h-3 w-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-white opacity-0 shadow transition-opacity group-hover/bar:opacity-100"
                  style={{ left: `${progressPct}%` }}
                />
              </div>

              <div className="flex items-center justify-between gap-gutter-md">
                <div className="flex items-center gap-gutter-sm">
                  <button
                    type="button"
                    onClick={togglePlay}
                    aria-label={playing ? "Pausar trailer" : "Reproduzir trailer"}
                    className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-white/90 transition-colors hover:bg-white/10 hover:text-white"
                  >
                    {playing ? (
                      <Pause size={18} fill="currentColor" />
                    ) : (
                      <Play size={18} fill="currentColor" />
                    )}
                  </button>

                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={toggleMute}
                      aria-label={muted || volume === 0 ? "Ativar som" : "Silenciar"}
                      className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-white/90 transition-colors hover:bg-white/10 hover:text-white"
                    >
                      {muted || volume === 0 ? (
                        <VolumeX size={18} />
                      ) : volume < 0.5 ? (
                        <Volume1 size={18} />
                      ) : (
                        <Volume2 size={18} />
                      )}
                    </button>
                    <input
                      type="range"
                      min={0}
                      max={1}
                      step={0.05}
                      value={muted ? 0 : volume}
                      aria-label="Volume do trailer"
                      onChange={(event) => {
                        const nextVol = parseFloat(event.target.value);
                        setVolume(nextVol);
                        setMuted(nextVol === 0);
                        revealControls();
                      }}
                      className="h-1 w-16 cursor-pointer accent-primary"
                    />
                  </div>

                  <span className="ml-1 font-mono text-mono-sm text-white/80 tabular-nums">
                    {formatMediaTime(currentTime)} / {formatMediaTime(duration)}
                  </span>
                </div>

                <div className="flex min-w-0 items-center gap-gutter-sm">
                  <span className="hidden truncate text-label-sm font-medium text-white/65 sm:inline">
                    {title}
                  </span>
                  <button
                    type="button"
                    onClick={toggleFullscreen}
                    aria-label={isFullscreen ? "Sair da tela cheia" : "Tela cheia"}
                    className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm text-white/90 transition-colors hover:bg-white/10 hover:text-white"
                  >
                    {isFullscreen ? <Minimize size={17} /> : <Maximize size={17} />}
                  </button>
                </div>
              </div>
            </div>
          </>
        )}
      </div>
    </div>,
    document.body,
  );
}
