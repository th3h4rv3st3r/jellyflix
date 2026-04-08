import { Check } from 'lucide-react';

interface PlayedIndicatorProps {
  label?: string;
  className?: string;
  iconClassName?: string;
}

export function PlayedIndicator({
  label,
  className = '',
  iconClassName = 'h-3.5 w-3.5',
}: PlayedIndicatorProps) {
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border border-netflix-red/35 bg-netflix-red/18 px-2.5 py-1 text-[10px] font-semibold uppercase tracking-[0.16em] text-netflix-red ${className}`.trim()}
    >
      <Check className={iconClassName} />
      {label ? <span>{label}</span> : null}
    </span>
  );
}
