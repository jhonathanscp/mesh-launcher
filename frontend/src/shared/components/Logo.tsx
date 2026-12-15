/** Nova logo oficial do Mesh (imagem gerada de logo.jpeg, servida em /logo.png). */
export function MeshLogo({ size = 32 }: { size?: number }) {
  return (
    <img
      src="/logo.png"
      alt="Mesh"
      width={size}
      height={size}
      className="shrink-0 rounded-[22%] object-cover"
    />
  );
}
