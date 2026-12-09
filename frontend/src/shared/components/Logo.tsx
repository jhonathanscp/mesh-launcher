/** Logo geométrico MESH (hexágono vazado do design system). */
export function MeshLogo({ size = 32 }: { size?: number }) {
  return (
    <div
      className="flex shrink-0 items-center justify-center rounded bg-primary shadow-lg shadow-primary/30 ring-1 ring-primary-glow/60"
      style={{ width: size, height: size }}
      aria-hidden="true"
    >
      <svg
        width={size / 2}
        height={size / 2}
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="2.2"
        className="text-on-primary"
      >
        <path d="M12 3L20 7.5V16.5L12 21L4 16.5V7.5L12 3Z" />
        <path d="M12 12L20 7.5M12 12V21M12 12L4 7.5" />
      </svg>
    </div>
  );
}
