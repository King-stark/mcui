interface BrandLogoProps {
  size?: number;
  shadow?: string;
  className?: string;
}

export default function BrandLogo({ size = 30, shadow, className }: BrandLogoProps) {
  const radius = Math.round(size * 0.25);
  return (
    <span
      className={className}
      aria-hidden="true"
      style={{
        width: size,
        height: size,
        borderRadius: radius,
        background: 'var(--mcui-accent-gradient)',
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        flexShrink: 0,
        boxShadow: shadow ?? '0 4px 12px -4px var(--mcui-accent-shadow)',
      }}
    >
      <svg
        width={Math.round(size * 0.72)}
        height={Math.round(size * 0.72)}
        viewBox="0 0 64 64"
        fill="none"
        xmlns="http://www.w3.org/2000/svg"
      >
        <path
          d="M12 48V16L32 36L52 16V48"
          stroke="#ffffff"
          strokeWidth="9"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
    </span>
  );
}
