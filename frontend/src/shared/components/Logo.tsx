/** Nova logo oficial do Mesh (PNG transparente recortado em /logo.png). */
export function MeshLogo({ size = 32 }: { size?: number }) {
  return (
    <img
      src="/logo.png"
      alt="Mesh"
      width={size}
      height={size}
      className="shrink-0 object-contain"
    />
  );
}
