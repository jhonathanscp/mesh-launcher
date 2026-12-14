/** Logo geométrico MESH — idêntico ao do mesh-server (quadrado arredondado
 * roxo #5B21B6 + "M" branco + ponto de acento #A78BFA). */
export function MeshLogo({ size = 32 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 28 28"
      fill="none"
      aria-hidden="true"
      focusable="false"
      className="shrink-0"
    >
      <rect width="28" height="28" rx="7" fill="#5B21B6" />
      <path
        d="M7 20V8L14 14.5L21 8V20"
        stroke="#F4F4F6"
        strokeWidth="2.2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle cx="14" cy="19.5" r="1.5" fill="#A78BFA" />
    </svg>
  );
}
